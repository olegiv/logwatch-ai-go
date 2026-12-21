// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

var (
	logwatchService = regexp.MustCompile(`(?i)^-+[ \t]+([\w-]+)[ \t]+(begin|end)[ \t]+-+$`)
	sshLoginSource  = regexp.MustCompile(`^([[:xdigit:].:]+)(?:[ \t]+\([^()]+\))?:[ \t]+[0-9]+[ \t]+Times?$`)
)

// filterTrustedSSHLogins filters Logwatch's successful SSH login table using
// the address field of each row. The remainder of the report stays available
// to the analyzer, including PAM totals that have no recorded source IP.
func filterTrustedSSHLogins(report string, trustedIPs []netip.Prefix) string {
	const heading = "Users logging in through sshd:"
	lines := strings.Split(report, "\n")
	var inSSHD bool
	var output []string
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if marker := logwatchService.FindStringSubmatch(trimmed); marker != nil {
			inSSHD = strings.EqualFold(marker[1], "sshd") && strings.EqualFold(marker[2], "begin")
		}
		i++
		if !inSSHD || trimmed != heading {
			output = append(output, line)
			continue
		}

		headingIndent := len(line) - len(strings.TrimLeft(line, " \t"))
		end := i
		for end < len(lines) && strings.TrimSpace(lines[end]) != "" &&
			len(lines[end])-len(strings.TrimLeft(lines[end], " \t")) > headingIndent {
			end++
		}
		rows := filterSSHLoginRows(lines[i:end], trustedIPs)
		if len(rows) > 0 || i == end {
			output = append(output, line)
			output = append(output, rows...)
		}
		i = end
	}
	return strings.Join(output, "\n")
}

func filterSSHLoginRows(lines []string, trustedIPs []netip.Prefix) []string {
	var rows []string
	var pendingAccountLine string
	var hasAccount, removedSource bool
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if name, found := strings.CutSuffix(trimmed, ":"); found && !strings.ContainsAny(name, " \t:") {
			if pendingAccountLine != "" && !removedSource {
				rows = append(rows, pendingAccountLine)
			}
			hasAccount = true
			pendingAccountLine = line
			removedSource = false
			continue
		}
		if fields := sshLoginSource.FindStringSubmatch(trimmed); hasAccount && fields != nil {
			if addr, err := netip.ParseAddr(fields[1]); err == nil {
				addr = addr.Unmap()
				if slices.ContainsFunc(trustedIPs, func(prefix netip.Prefix) bool { return prefix.Contains(addr) }) {
					removedSource = true
					continue
				}
			}
		}
		if pendingAccountLine != "" {
			rows = append(rows, pendingAccountLine)
			pendingAccountLine = ""
		}
		rows = append(rows, line)
	}
	if pendingAccountLine != "" && !removedSource {
		rows = append(rows, pendingAccountLine)
	}
	return rows
}
