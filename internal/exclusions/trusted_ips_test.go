// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package exclusions

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadTrustedIPs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "exclusions.json")
	contents := `{"version":"1.3","trusted_ips":["192.0.2.10","198.51.100.77/255.255.255.0","2001:db8:42::a/48","::ffff:203.0.113.9"]}`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := cfg.TrustedIPPrefixes()
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("192.0.2.10/32"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("2001:db8:42::/48"),
		netip.MustParsePrefix("203.0.113.9/32"),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("trusted prefixes = %v, want %v", got, want)
	}
}

func TestValidateTrustedIPs(t *testing.T) {
	cases := []struct {
		name    string
		version string
		entries []string
		want    string
	}{
		{"existing config", "1.2", nil, ""},
		{"IPv4 CIDR", "1.3", []string{"192.0.2.17/24", "2001:db8::17"}, ""},
		{"old version", "1.2", []string{"192.0.2.10"}, "requires exclusions version 1.3"},
		{"malformed mask", "1.3", []string{"192.0.2.10/255.0.255.0"}, "trusted_ips[0]"},
		{"invalid address", "1.3", []string{"192.0.2.999"}, "trusted_ips[0]"},
		{"empty entry", "1.3", []string{" "}, "trusted_ips[0]"},
		{"duplicate network", "1.3", []string{"192.0.2.12/24", "192.0.2.17/255.255.255.0"}, "duplicate network"},
		{"duplicate mapped IP", "1.3", []string{"192.0.2.10", "::ffff:192.0.2.10/128"}, "duplicate network"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Version: tc.version, TrustedIPs: tc.entries}
			if err := cfg.Validate(); (err == nil && tc.want != "") || (err != nil && (tc.want == "" || !strings.Contains(err.Error(), tc.want))) {
				t.Fatalf("Validate() = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestValidateTrustedSSHFingerprints(t *testing.T) {
	const fingerprint = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	for _, tc := range []struct {
		name, version string
		ips, keys     []string
		valid         bool
	}{
		{"fingerprint and trusted IP", "1.4", []string{"192.0.2.10"}, []string{fingerprint}, true},
		{"existing IP-only config", "1.3", []string{"192.0.2.10"}, nil, true},
		{"missing trusted IP", "1.4", nil, []string{fingerprint}, false},
		{"old version", "1.3", []string{"192.0.2.10"}, []string{fingerprint}, false},
		{"wrong format", "1.4", []string{"192.0.2.10"}, []string{"SHA256:short"}, false},
		{"duplicate fingerprint", "1.4", []string{"192.0.2.10"}, []string{fingerprint, fingerprint}, false},
		{"case-distinct fingerprints", "1.4", []string{"192.0.2.10"}, []string{fingerprint, "SHA256:a" + strings.Repeat("A", 42)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Version: tc.version, TrustedIPs: tc.ips, TrustedSSHFingerprints: tc.keys}
			if err := cfg.Validate(); (err == nil) != tc.valid {
				t.Fatalf("Validate() = %v, want valid=%t", err, tc.valid)
			}
		})
	}
}
