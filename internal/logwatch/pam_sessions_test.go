// Copyright (c) 2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"encoding/json"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

const dailyPAMReport = " ################### Logwatch 7.7 ####################\n" +
	"        Date Range Processed: yesterday\n" +
	"                              ( 2026-Dec-20 )\n" +
	"                              Period is day.\n" +
	"        Logfiles for Host: leon\n" +
	" --------------------- pam_unix Begin --------------------\n" +
	" sshd:\n" +
	"    Sessions Opened:\n" +
	"       root(uid=0) by root: 2 Time(s)\n" +
	"    Authentication Failures:\n" +
	"       root(uid=0) by root: 2 Time(s)\n" +
	" su-l:\n" +
	"    Sessions Opened:\n" +
	"       root(uid=0) by root: 2 Time(s)\n" +
	" ---------------------- pam_unix End ----------------------\n"

const fixtureKey = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func TestPAMJournalCorrelation(t *testing.T) {
	day, ok := logwatchReportDay(dailyPAMReport, time.UTC)
	if !ok || day.hostname != "leon" || !day.start.Equal(time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("wrong report day: %+v", day)
	}

	accepted := "Accepted publickey for root from 192.0.2.10 port 12345 ssh2: RSA " + fixtureKey
	opened := "pam_unix(sshd:session): session opened for user root(uid=0) by root(uid=0)"
	type entry struct {
		at        time.Duration
		pid, boot string
		message   string
	}
	for _, tc := range []struct {
		name    string
		entries []entry
		want    int
	}{
		{"verified match", []entry{{0, "42", "boot", accepted}, {time.Millisecond, "42", "boot", opened}}, 1},
		{"reused PID on another connection", []entry{
			{0, "42", "boot", accepted},
			{time.Millisecond, "42", "boot", opened},
			{time.Minute, "42", "boot", accepted},
			{time.Minute + time.Millisecond, "42", "boot", opened},
		}, 2},
		{"different user", []entry{
			{0, "42", "boot", strings.Replace(accepted, "for root ", "for alice ", 1)},
			{time.Millisecond, "42", "boot", opened},
		}, 0},
		{"different PID", []entry{{0, "42", "boot", accepted}, {time.Millisecond, "43", "boot", opened}}, 0},
		{"different boot", []entry{{0, "42", "boot1", accepted}, {time.Millisecond, "42", "boot2", opened}}, 0},
		{"too late", []entry{{0, "42", "boot", accepted}, {31 * time.Second, "42", "boot", opened}}, 0},
		{"open before login", []entry{{time.Millisecond, "42", "boot", accepted}, {0, "42", "boot", opened}}, 0},
		{"untrusted IP", []entry{
			{0, "42", "boot", strings.Replace(accepted, "192.0.2.10", "192.0.2.11", 1)},
			{time.Millisecond, "42", "boot", opened},
		}, 0},
		{"different key", []entry{
			{0, "42", "boot", strings.Replace(accepted, fixtureKey, "SHA256:BAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", 1)},
			{time.Millisecond, "42", "boot", opened},
		}, 0},
		{"password login", []entry{
			{0, "42", "boot", "Accepted password for root from 192.0.2.10 port 12345 ssh2"},
			{time.Millisecond, "42", "boot", opened},
		}, 0},
		{"ambiguous duplicate open", []entry{
			{0, "42", "boot", accepted},
			{time.Millisecond, "42", "boot", opened},
			{2 * time.Millisecond, "42", "boot", opened},
		}, 0},
		{"authenticated before midnight", []entry{
			{-time.Millisecond, "42", "boot", accepted}, {0, "42", "boot", opened},
		}, 1},
		{"session outside report day", []entry{
			{24*time.Hour - time.Millisecond, "42", "boot", accepted}, {24 * time.Hour, "42", "boot", opened},
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var journal strings.Builder
			encoder := json.NewEncoder(&journal)
			for _, row := range tc.entries {
				if err := encoder.Encode(map[string]string{
					"_HOSTNAME":            "leon",
					"_PID":                 row.pid,
					"SYSLOG_PID":           "42", // The correlation uses only _PID.
					"_BOOT_ID":             row.boot,
					"__REALTIME_TIMESTAMP": strconv.FormatInt(day.start.Add(row.at).UnixMicro(), 10),
					"MESSAGE":              row.message,
				}); err != nil {
					t.Fatal(err)
				}
			}
			events, ok := parseSSHJournal(strings.NewReader(journal.String()), day.hostname)
			if !ok {
				t.Fatal("could not parse journal fixture")
			}
			trustedIPs := []netip.Prefix{netip.MustParsePrefix("192.0.2.10/32")}
			totals := correlatePAMSessions(events, day, trustedIPs, []string{fixtureKey})
			if got := totals["root(uid=0) by root"].trusted; got != tc.want {
				t.Errorf("matched %d sessions, want %d", got, tc.want)
			}
		})
	}
}

func TestFilterTrustedPAMSessions(t *testing.T) {
	const row = "root(uid=0) by root"
	for _, tc := range []struct {
		name  string
		total pamSessionTotal
		want  string
	}{
		{"all verified", pamSessionTotal{observed: 2, trusted: 2}, "sshd:\n    Sessions Opened:\n\n"},
		{"mixed", pamSessionTotal{observed: 2, trusted: 1}, "sshd:\n    Sessions Opened:\n       " + row + ": 1 Time(s)"},
		{"partial journal", pamSessionTotal{observed: 1, trusted: 1}, dailyPAMReport},
		{"more journal events", pamSessionTotal{observed: 3, trusted: 2}, dailyPAMReport},
		{"no verified sessions", pamSessionTotal{observed: 2, trusted: 0}, dailyPAMReport},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := filterTrustedPAMSessions(dailyPAMReport, map[string]pamSessionTotal{row: tc.total})
			if !strings.Contains(got, tc.want) {
				t.Errorf("unexpected PAM report:\n%s", got)
			}
			for _, untouched := range []string{"Authentication Failures:\n       " + row + ": 2", "su-l:\n    Sessions Opened:\n       " + row + ": 2"} {
				if !strings.Contains(got, untouched) {
					t.Errorf("unrelated data changed: %s", untouched)
				}
			}
		})
	}
	if events, ok := parseSSHJournal(strings.NewReader("{invalid"), "leon"); ok || events != nil {
		t.Fatal("malformed journal must provide no evidence")
	}
}
