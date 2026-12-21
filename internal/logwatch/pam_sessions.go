// Copyright (c) 2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	dailyReportDate = regexp.MustCompile(`(?m)^[ \t]*Date Range Processed:[ \t]*(?:today|yesterday)[ \t]*\r?\n[ \t]*\([ \t]*(\d{4}-[A-Za-z]{3}-\d{2})[ \t]*\)[ \t]*\r?\n[ \t]*Period is day\.[ \t]*\r?$`)
	reportHostname  = regexp.MustCompile(`(?m)^[ \t]*Logfiles for Host:[ \t]*([A-Za-z0-9.-]+)[ \t]*\r?$`)
	pamReportRow    = regexp.MustCompile(`^(       )([^:]+): ([0-9]+) Time\(s\)([ \t\r]*)$`)
)

type reportDay struct {
	start, end time.Time
	hostname   string
}

func logwatchReportDay(report string, location *time.Location) (reportDay, bool) {
	// Only the header identifies the day and host of the input report.
	header, _, found := strings.Cut(report, "\n ---------------------")
	if !found {
		return reportDay{}, false
	}
	dates := dailyReportDate.FindAllStringSubmatch(header, 2)
	hosts := reportHostname.FindAllStringSubmatch(header, 2)
	if len(dates) != 1 || len(hosts) != 1 {
		return reportDay{}, false
	}
	start, err := time.ParseInLocation("2006-Jan-02", dates[0][1], location)
	if err != nil {
		return reportDay{}, false
	}
	return reportDay{start: start, end: start.AddDate(0, 0, 1), hostname: hosts[0][1]}, true
}

type pamSessionTotal struct {
	observed int
	trusted  int
}

func correlatePAMSessions(events []sshAuthEvent, day reportDay, networks []netip.Prefix, fingerprints []string) map[string]pamSessionTotal {
	totals := make(map[string]pamSessionTotal)
	processes := make(map[sshProcess][]sshAuthEvent)
	for _, event := range events {
		if event.at.Before(day.start.Add(-sshPAMMatchWindow)) || event.at.After(day.end.Add(sshPAMMatchWindow)) {
			continue
		}
		processes[event.process] = append(processes[event.process], event)
		if event.pamRow != "" && inReportDay(event.at, day) {
			total := totals[event.pamRow]
			total.observed++
			totals[event.pamRow] = total
		}
	}

	for _, records := range processes {
		slices.SortFunc(records, func(a, b sshAuthEvent) int { return a.at.Compare(b.at) })
		for first := 0; first < len(records); {
			end := first + 1
			for end < len(records) && records[end].at.Sub(records[end-1].at) <= sshPAMMatchWindow {
				end++
			}
			// Require an unambiguous pair within one process and time window.
			// A PID can be reused in a later window.
			if end-first == 2 {
				login, session := records[first], records[first+1]
				if trustedPAMPair(login, session, day, networks, fingerprints) {
					total := totals[session.pamRow]
					total.trusted++
					totals[session.pamRow] = total
				}
			}
			first = end
		}
	}
	return totals
}

func inReportDay(at time.Time, day reportDay) bool {
	return !at.Before(day.start) && at.Before(day.end)
}

func trustedPAMPair(login, session sshAuthEvent, day reportDay, networks []netip.Prefix, fingerprints []string) bool {
	return login.pamRow == "" && session.pamRow != "" && login.user == session.user && session.at.After(login.at) &&
		inReportDay(session.at, day) && login.fingerprint != "" && slices.Contains(fingerprints, login.fingerprint) &&
		slices.ContainsFunc(networks, func(network netip.Prefix) bool { return network.Contains(login.source) })
}

func filterTrustedPAMSessions(report string, totals map[string]pamSessionTotal) string {
	if len(totals) == 0 {
		return report
	}

	// Logwatch's indentation distinguishes services, categories and individual
	// rows. Only rewrite the sshd Sessions Opened rows in its pam_unix section.
	lines := strings.Split(report, "\n")
	var inPAM, inSSH, inOpens bool
	rows := make(map[string][]int)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if marker := logwatchService.FindStringSubmatch(trimmed); marker != nil {
			inPAM = strings.EqualFold(marker[1], "pam_unix") && strings.EqualFold(marker[2], "begin")
			inSSH, inOpens = false, false
		}
		if !inPAM || trimmed == "" {
			continue
		}
		switch len(line) - len(strings.TrimLeft(line, " \t")) {
		case 1:
			inSSH, inOpens = trimmed == "sshd:", false
		case 4:
			inOpens = inSSH && trimmed == "Sessions Opened:"
		case 7:
			if inOpens {
				if fields := pamReportRow.FindStringSubmatch(line); fields != nil {
					rows[fields[2]] = append(rows[fields[2]], i)
				}
			}
		}
	}

	for row, positions := range rows {
		total := totals[row]
		if len(positions) != 1 || total.trusted == 0 {
			continue
		}
		i := positions[0]
		fields := pamReportRow.FindStringSubmatch(lines[i])
		count, err := strconv.Atoi(fields[3])
		// The journal and report must agree on the full aggregate before using
		// the individually attributed opens to reduce its count.
		if err != nil || count != total.observed || total.trusted > count {
			continue
		}
		if count == total.trusted {
			lines[i] = ""
		} else {
			lines[i] = fields[1] + row + ": " + strconv.Itoa(count-total.trusted) + " Time(s)" + fields[4]
		}
	}
	return strings.Join(lines, "\n")
}
