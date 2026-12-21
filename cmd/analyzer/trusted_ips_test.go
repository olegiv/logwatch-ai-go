// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/olegiv/logwatch-ai-go/internal/config"
	"github.com/olegiv/logwatch-ai-go/internal/exclusions"
)

func TestLogwatchTrustedIPsReachAnalysis(t *testing.T) {
	const report = ` --------------------- pam_unix Begin --------------------

 sshd:
    Sessions Opened:
       root(uid=0) by root: 179 Time(s)
       operator(uid=1001) by root: 4 Time(s)
    Sessions Closed:
       root(uid=0) by root: 176 Time(s)
 su-l:
    Sessions Opened:
       root(uid=0) by root: 175 Time(s)

 ---------------------- pam_unix End ----------------------
 --------------------- SSHD Begin ------------------------

 Users logging in through sshd:
    root:
       192.0.2.10 (admin.example): 175 Times
       192.0.2.100 (other.example): 1 Time
    operator:
       198.51.100.42: 2 Times
       2001:db8:42::17: 1 Time
       ::ffff:192.0.2.10: 1 Time

 Received disconnect:
    from 203.0.113.2 while contacting 192.0.2.10: 3 Times

 ---------------------- SSHD End -------------------------
 --------------------- httpd Begin -----------------------
    192.0.2.10 (admin.example): 175 Times
 ---------------------- httpd End ------------------------
`
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "logwatch.txt")
	exclusionPath := filepath.Join(dir, "exclusions.json")
	if err := os.WriteFile(reportPath, []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exclusionPath, []byte(`{"version":"1.3","trusted_ips":["192.0.2.10","198.51.100.0/24","2001:db8:42::/48"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	trusted, _, err := exclusions.Load(exclusionPath)
	if err != nil {
		t.Fatal(err)
	}
	const historical = "Previous summary reported 175 successful root logins from 192.0.2.10."
	for _, tc := range []struct {
		name       string
		exclusions *exclusions.Config
	}{
		{"without trusted sources", nil},
		{"with trusted sources", trusted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, err := createLogSource(&config.Config{LogSourceType: "logwatch", MaxLogSizeMB: 1, Exclusions: tc.exclusions})
			if err != nil {
				t.Fatal(err)
			}
			content, err := source.Reader.Read(reportPath)
			if err != nil {
				t.Fatal(err)
			}
			prompt := source.PromptBuilder.GetUserPrompt(content, historical, nil)
			if tc.exclusions == nil {
				if content != report || strings.Contains(prompt, "TRUSTED SOURCE NETWORKS") {
					t.Fatal("the report or prompt changed without trusted IPs")
				}
				return
			}

			for _, want := range []string{
				"root:\n       192.0.2.100 (other.example): 1 Time",
				"sshd:\n    Sessions Opened:\n       root(uid=0) by root: 179 Time(s)\n       operator(uid=1001) by root: 4 Time(s)",
				"Sessions Closed:\n       root(uid=0) by root: 176 Time(s)",
				"su-l:\n    Sessions Opened:\n       root(uid=0) by root: 175 Time(s)",
				"from 203.0.113.2 while contacting 192.0.2.10: 3 Times",
				"httpd Begin -----------------------\n    192.0.2.10 (admin.example): 175 Times",
				"TRUSTED SOURCE NETWORKS (operator configuration):",
				"192.0.2.10/32", "198.51.100.0/24", "2001:db8:42::/48",
				"solely to a matching source", "including in historical context",
				"IPv4-mapped IPv6 addresses as IPv4", "as unattributed PAM sessions",
			} {
				if !strings.Contains(prompt, want) {
					t.Errorf("analysis prompt missing %q", want)
				}
			}
			for _, unexpected := range []string{
				"root:\n       192.0.2.10 (admin.example)", "operator:",
				"198.51.100.42", "2001:db8:42::17", "::ffff:192.0.2.10",
			} {
				if strings.Contains(prompt, unexpected) {
					t.Errorf("analysis prompt still contains filtered SSH data %q", unexpected)
				}
			}
		})
	}
}
