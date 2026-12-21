// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"net/netip"
	"strings"
	"testing"
)

func TestFilterTrustedSSHLoginsPreservesPAM(t *testing.T) {
	const sshd = " --------------------- SSHD Begin ------------------------\n" +
		" Users logging in through sshd:\n" +
		"    root:\n" +
		"       192.0.2.10: 175 Times\n" +
		" ---------------------- SSHD End -------------------------\n"
	for _, count := range []string{"174", "175", "179"} {
		t.Run(count, func(t *testing.T) {
			pam := " --------------------- pam_unix Begin --------------------\n" +
				" sshd:\n    Sessions Opened:\n       root(uid=0) by root: " + count + " Time(s)\n" +
				" ---------------------- pam_unix End ----------------------\n"
			got := filterTrustedSSHLogins(pam+sshd, []netip.Prefix{netip.MustParsePrefix("192.0.2.10/32")})
			if !strings.HasPrefix(got, pam) {
				t.Errorf("PAM source-free total of %s changed in the filtered report", count)
			}
			if strings.Contains(got, "192.0.2.10") {
				t.Error("trusted source remained in the SSH login table")
			}
		})
	}
}

func TestFilterTrustedSSHLoginsNormalizesMappedIP(t *testing.T) {
	const report = ` --------------------- SSHD Begin ------------------------
 Users logging in through sshd:
    root:
       192.0.2.10: 1 Time
       ::ffff:192.0.2.10: 2 Times
       2001:db8::10: 3 Times
 ---------------------- SSHD End -------------------------`
	for _, tc := range []struct {
		network  string
		wantIPv4 bool
		wantIPv6 bool
	}{
		{"::/0", true, false},
		{"192.0.2.0/24", false, true},
	} {
		t.Run(tc.network, func(t *testing.T) {
			got := filterTrustedSSHLogins(report, []netip.Prefix{netip.MustParsePrefix(tc.network)})
			for _, row := range []string{"       192.0.2.10: 1 Time", "       ::ffff:192.0.2.10: 2 Times"} {
				if strings.Contains(got, row) != tc.wantIPv4 {
					t.Errorf("presence of IPv4 row %q should be %t", strings.TrimSpace(row), tc.wantIPv4)
				}
			}
			if strings.Contains(got, "2001:db8::10: 3 Times") != tc.wantIPv6 {
				t.Errorf("presence of native IPv6 row should be %t", tc.wantIPv6)
			}
		})
	}
}
