// Copyright (c) 2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/olegiv/logwatch-ai-go/internal/analyzer"
)

var pamCaptureLine = regexp.MustCompile(`^([A-Za-z]{3} [ 0-9][0-9] [0-9]{2}:[0-9]{2}:[0-9]{2}) ([A-Za-z0-9.-]+) sshd(?:-session)?\[([1-9][0-9]*)\]: (pam_unix\(sshd:session\): session opened for user .+)$`)

// PAMStats describes the pre-compression decision without disclosing any
// user, host, key, source, PID or content from the report.
type PAMStats struct {
	Status                                    string
	Captured, JournalOpens, Verified, Removed int
}

func (r *Reader) correlatePAMReport(path, report string) (string, PAMStats) {
	capturePath := path + ".pam-evidence"
	capture, err := analyzer.ReadSourceFileWithGuards(capturePath, analyzer.FileReadOptions{
		SourceLabel: "Logwatch PAM evidence",
		MaxAge:      24 * time.Hour,
		MaxSizeMB:   16,
		Within:      filepath.Dir(capturePath),
		Owners:      []int{0},
		OwnerOnly:   true,
	}, func(string) error { return nil })
	if err != nil {
		return report, PAMStats{Status: "capture_unavailable"}
	}
	return r.applyPAMEvidence(report, capture, readSSHJournal)
}

func (r *Reader) applyPAMEvidence(report, capture string, journal func(reportDay) []sshAuthEvent) (string, PAMStats) {
	day, captured, ok := parsePAMCapture(report, capture)
	if !ok {
		return report, PAMStats{Status: "capture_invalid"}
	}
	var stats PAMStats
	for _, n := range captured {
		stats.Captured += n
	}
	events := journal(day)
	if len(events) == 0 {
		stats.Status = "journal_unavailable"
		return report, stats
	}
	for _, e := range events {
		if e.pamRow != "" && inReportDay(e.at, day) {
			stats.JournalOpens++
		}
	}
	if !samePAMInput(events, day, captured) {
		stats.Status = "journal_mismatch"
		return report, stats
	}
	totals, logins := correlatePAMSessions(events, day, r.trustedIPs, r.trustedFingerprints)
	for _, total := range totals {
		stats.Verified += total.trusted
	}
	report, stats.Removed = filterTrustedPAMSessions(report, totals)
	switch {
	case stats.Verified == 0:
		stats.Status = "no_verified_pairs"
	case stats.Verified != stats.Removed:
		stats.Status = "aggregate_mismatch"
	default:
		stats.Status = "applied"
		report = filterTrustedSSHLogins(report, r.trustedIPs, logins)
	}
	return report, stats
}

// The collector binds its original input and civil-day bounds to the exact
// report bytes. The date in the report is a label, not a timezone assumption.
func parsePAMCapture(report, capture string) (reportDay, map[string]int, bool) {
	day, ok := logwatchReportDay(report, time.UTC)
	header, records, found := strings.Cut(capture, "\n")
	fields := strings.Fields(header)
	if !ok || !found || len(fields) != 5 || fields[0] != "logwatch-ai-pam-v1" ||
		fields[2] != day.start.Format("2006-Jan-02") {
		return reportDay{}, nil, false
	}
	digest := sha256.Sum256([]byte(report))
	if fields[1] != hex.EncodeToString(digest[:]) {
		return reportDay{}, nil, false
	}
	start, startErr := strconv.ParseInt(fields[3], 10, 64)
	end, endErr := strconv.ParseInt(fields[4], 10, 64)
	day.start, day.end = time.Unix(start, 0), time.Unix(end, 0)
	if span := day.end.Sub(day.start); startErr != nil || endErr != nil || span < 22*time.Hour || span > 26*time.Hour {
		return reportDay{}, nil, false
	}

	input := make(map[string]int)
	for line := range strings.SplitSeq(strings.TrimSuffix(records, "\n"), "\n") {
		fields := pamCaptureLine.FindStringSubmatch(line)
		if fields == nil || fields[2] != day.hostname || !sshJournalPAMOpen.MatchString(fields[4]) {
			return reportDay{}, nil, false
		}
		identity := strings.Join(fields[1:], " ")
		input[identity]++
	}
	return day, input, true
}

func samePAMInput(events []sshAuthEvent, day reportDay, capture map[string]int) bool {
	input := make(map[string]int)
	for _, event := range events {
		if event.pamRow == "" || !inReportDay(event.at, day) {
			continue
		}
		if event.pamInput == "" {
			return false
		}
		input[event.pamInput]++
	}
	return len(capture) > 0 && maps.Equal(capture, input)
}
