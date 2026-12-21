// Copyright (c) 2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestPAMCaptureBindsReportHostAndWindow(t *testing.T) {
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.FixedZone("collector", 3600))
	row := "Dec 20 09:28:22 leon sshd[42]: pam_unix(sshd:session): session opened for user root(uid=0) by root(uid=0)\n"
	evidence := fmt.Sprintf("logwatch-ai-pam-v1 %x 2026-Dec-20 %d %d\n%s",
		sha256.Sum256([]byte(dailyPAMReport)), start.Unix(), start.Add(24*time.Hour).Unix(), row)

	day, capture, ok := parsePAMCapture(dailyPAMReport, evidence)
	if !ok || day.hostname != "leon" || !day.start.Equal(start) || len(capture) != 1 {
		t.Fatalf("did not preserve the collector's window: %#v, %v", day, ok)
	}

	for _, tc := range []struct {
		name, report, evidence string
	}{
		{"different report", dailyPAMReport + "\n", evidence},
		{"different report day", dailyPAMReport, strings.Replace(evidence, "2026-Dec-20", "2026-Dec-21", 1)},
		{"different record host", dailyPAMReport, strings.Replace(evidence, " leon ", " other ", 1)},
		{"no capture", dailyPAMReport, strings.SplitN(evidence, "\n", 2)[0] + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, ok := parsePAMCapture(tc.report, tc.evidence); ok {
				t.Fatal("accepted mismatched evidence")
			}
		})
	}
}

func TestPAMInputRequiresRecordIdentity(t *testing.T) {
	day, _ := logwatchReportDay(dailyPAMReport, time.UTC)
	const identity = "Dec 20 09:28:22 leon 42 pam_unix(sshd:session): session opened for user root(uid=0) by root(uid=0)"
	const row = "root(uid=0) by root"
	event := sshAuthEvent{at: day.start.Add(time.Hour), pamRow: row, pamInput: identity}
	capture := map[string]int{identity: 1}
	if !samePAMInput([]sshAuthEvent{event}, day, capture) {
		t.Fatal("rejected the original capture")
	}
	different := strings.Replace(identity, "leon 42 ", "leon 53 ", 1)
	for _, tc := range []struct {
		name    string
		events  []sshAuthEvent
		capture map[string]int
	}{
		{"same count with different inputs", []sshAuthEvent{event}, map[string]int{different: 1}},
		{"missing journal", nil, capture},
		{"incomplete capture", []sshAuthEvent{event, event}, capture},
		{"outside the collection window", []sshAuthEvent{{at: day.end, pamRow: row, pamInput: identity}}, capture},
		{"absent timestamp", []sshAuthEvent{{at: event.at, pamRow: row}}, capture},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if samePAMInput(tc.events, day, tc.capture) {
				t.Fatal("accepted inconsistent evidence")
			}
		})
	}
}
