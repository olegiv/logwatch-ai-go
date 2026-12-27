// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	logwatchService = regexp.MustCompile(`(?i)^-+[ \t]+([\w-]+)[ \t]+(begin|end)[ \t]+-+$`)
	sshLoginSource  = regexp.MustCompile(`^([[:xdigit:].:]+)(?:[ \t]+\([^()]+\))?:[ \t]+([0-9]+)[ \t]+Times?$`)
)

// filterTrustedSSHLogins filters Logwatch's successful SSH login table using
// the address field of each row. The remainder of the report stays available
// to the analyzer, including PAM totals that have no recorded source IP.
func filterTrustedSSHLogins(report string, trustedIPs []netip.Prefix, verified map[loginSource]pamSessionTotal) string {
	const heading = "Users logging in through sshd:"
	if verified != nil && strings.Count(report, heading) != 1 {
		return report
	}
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
		rows := filterSSHLoginRows(lines[i:end], trustedIPs, verified)
		if len(rows) > 0 || i == end {
			output = append(output, line)
			output = append(output, rows...)
		}
		i = end
	}
	return strings.Join(output, "\n")
}

func filterSSHLoginRows(lines []string, trustedIPs []netip.Prefix, verified map[loginSource]pamSessionTotal) []string {
	var rows []string
	var pendingAccountLine string
	var account string
	var removedSource bool
	seen := make(map[loginSource]bool)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if name, found := strings.CutSuffix(trimmed, ":"); found && !strings.ContainsAny(name, " \t:") {
			if pendingAccountLine != "" && !removedSource {
				rows = append(rows, pendingAccountLine)
			}
			account = name
			pendingAccountLine = line
			removedSource = false
			continue
		}
		if fields := sshLoginSource.FindStringSubmatch(trimmed); account != "" && fields != nil {
			if addr, err := netip.ParseAddr(fields[1]); err == nil {
				addr = addr.Unmap()
				omit := slices.ContainsFunc(trustedIPs, func(prefix netip.Prefix) bool { return prefix.Contains(addr) })
				if verified != nil {
					// A mixed group may include a different key, a password
					// login or an unmatched acceptance. Keep it intact.
					key := loginSource{account, addr}
					if seen[key] {
						return lines
					}
					seen[key] = true
					total := verified[key]
					n, err := strconv.Atoi(fields[2])
					omit = omit && err == nil && n > 0 && total.observed == n && total.trusted == n
				}
				if omit {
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
