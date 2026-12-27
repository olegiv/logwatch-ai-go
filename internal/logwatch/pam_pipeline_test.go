// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Exercise the generator's wire format and journal JSON offline. No shell,
// credentials, journal access or model are needed.
func TestScheduledPAMCorrelation(t *testing.T) {
	const opens = 433
	const login = "Accepted publickey for root from 192.0.2.10 port 12345 ssh2: RSA " + fixtureKey
	const opened = "pam_unix(sshd:session): session opened for user root(uid=0) by root(uid=0)"
	const table = " --------------------- SSHD Begin --------------------\n Users logging in through sshd:\n    root:\n       192.0.2.10: 433 Times\n --------------------- SSHD End --------------------\n"
	prefix := netip.MustParsePrefix("192.0.2.10/32")
	reader := NewReader(1, false, 1000, prefix).WithTrustedSSHFingerprints([]string{fixtureKey})
	builder := NewPromptBuilder(prefix).WithSSHKeyChecks(true)
	start := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	report := strings.NewReplacer("2026-Dec-20", "2026-Dec-26", "leon", "fixture").Replace(dailyPAMReport)
	report = strings.Replace(report, "2 Time(s)", "433 Time(s)", 1) + table + strings.Repeat("routine access\n", 1200)
	var capture, journal strings.Builder
	encoder := json.NewEncoder(&journal)
	for i := range opens {
		at := start.Add(time.Duration(i+1) * time.Minute)
		stamp := at.Format(time.Stamp)
		pid := strconv.Itoa(i + 100)
		fmt.Fprintf(&capture, "%s fixture sshd[%s]: %s\n", stamp, pid, opened)
		for j, msg := range []string{login, opened} {
			err := encoder.Encode(map[string]string{
				"_PID": pid, "_HOSTNAME": "fixture", "_BOOT_ID": "boot", "MESSAGE": msg,
				"SYSLOG_TIMESTAMP": stamp + " ", "__REALTIME_TIMESTAMP": strconv.FormatInt(at.UnixMicro()+int64(j), 10),
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	bind := func(report string) string {
		return fmt.Sprintf("logwatch-ai-pam-v1 %x 2026-Dec-26 %d %d\n%s", sha256.Sum256([]byte(report)), start.Unix(), start.AddDate(0, 0, 1).Unix(), capture.String())
	}
	raw := journal.String()
	first, rest, _ := strings.Cut(raw, "\n")
	for _, tc := range []struct {
		name, journal string
		want          PAMStats
	}{
		{"complete", raw, PAMStats{"applied", opens, opens, opens, opens}},
		{"different key", strings.Replace(raw, fixtureKey, "SHA256:other", 1), PAMStats{"applied", opens, opens, 432, 432}},
		{"different source", strings.Replace(raw, "192.0.2.10", "192.0.2.11", 1), PAMStats{"applied", opens, opens, 432, 432}},
		{"password", strings.Replace(raw, login, "Accepted password for root from 192.0.2.10 port 12345 ssh2", 1), PAMStats{"applied", opens, opens, 432, 432}},
		{"missing login", rest, PAMStats{"applied", opens, opens, 432, 432}},
		{"ambiguous", first + "\n" + raw, PAMStats{"applied", opens, opens, 432, 432}},
		{"no trusted logins", strings.ReplaceAll(raw, fixtureKey, "SHA256:other"), PAMStats{"no_verified_pairs", opens, opens, 0, 0}},
		{"wrong identity", strings.Replace(raw, "Dec 26 00:01:00 ", "Dec 26 00:01:01 ", 2), PAMStats{"journal_mismatch", opens, opens, 0, 0}},
		{"missing open", strings.SplitN(rest, "\n", 2)[1], PAMStats{"journal_mismatch", opens, 432, 0, 0}},
		{"malformed journal", raw + "{", PAMStats{"journal_unavailable", opens, 0, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filtered, stats := reader.applyPAMEvidence(report, bind(report), func(day reportDay) []sshAuthEvent {
				events, _ := parseSSHJournal(strings.NewReader(tc.journal), day.hostname)
				return events
			})
			if stats != tc.want {
				t.Fatalf("got %+v, want %+v", stats, tc.want)
			}
			checkPAMPrompt(t, builder, filtered, opens-tc.want.Removed)
		})
	}
	t.Run("aggregate mismatch", func(t *testing.T) {
		mismatch := strings.Replace(report, "433 Time(s)", "434 Time(s)", 1)
		got, stats := reader.applyPAMEvidence(mismatch, bind(mismatch), func(day reportDay) []sshAuthEvent {
			events, _ := parseSSHJournal(strings.NewReader(raw), day.hostname)
			return events
		})
		if got != mismatch || stats.Status != "aggregate_mismatch" || stats.Removed != 0 {
			t.Fatal("report mismatch changed the input")
		}
	})
	t.Run("mismatched digest", func(t *testing.T) {
		got, stats := reader.applyPAMEvidence(report, bind(report+"\n"), func(reportDay) []sshAuthEvent { t.Fatal("unexpected journal read"); return nil })
		if got != report || stats.Status != "capture_invalid" {
			t.Fatal("invalid capture changed the input")
		}
	})
	t.Run("missing evidence", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "report")
		if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
			t.Fatal(err)
		}
		var stats PAMStats
		reader.SetPAMReporter(func(s PAMStats) { stats = s })
		got, err := reader.Read(path)
		if err != nil || got != report || stats.Status != "capture_unavailable" {
			t.Fatal("missing evidence must preserve all SSH and PAM rows")
		}
	})
}

func checkPAMPrompt(t *testing.T, builder *PromptBuilder, filtered string, remaining int) {
	t.Helper()
	const row = "       root(uid=0) by root: "
	const history = "Previous report claimed 433 unexplained sessions"
	compressed, err := NewPreprocessor(1000).Process(filtered)
	if err != nil {
		t.Fatal(err)
	}
	prompt := builder.GetUserPrompt(compressed, history, nil)
	current, _, ok := strings.Cut(prompt, "HISTORICAL CONTEXT:")
	if !ok || strings.Contains(current, history) || strings.Contains(prompt, fixtureKey) || strings.Contains(prompt, "Accepted publickey") {
		t.Fatal("history or private input crossed evidence boundary")
	}
	if remaining == 0 {
		if strings.Contains(current, "433") || strings.Contains(current, "Users logging in through sshd:") {
			t.Error("trusted sessions still in prompt")
		}
	} else {
		if !strings.Contains(current, fmt.Sprintf("sshd:\n    Sessions Opened:\n%s%d Time(s)", row, remaining)) || !strings.Contains(current, "192.0.2.10: 433 Times") {
			t.Error("missing unresolved open or mixed login group")
		}
	}
	if !strings.Contains(current, "Authentication Failures:\n"+row+"2 Time(s)") || !strings.Contains(prompt, "a trusted address alone is insufficient") {
		t.Error("missing independent evidence or key requirement")
	}
}
