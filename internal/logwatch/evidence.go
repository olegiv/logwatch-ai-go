// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/olegiv/logwatch-ai-go/internal/analyzer"
)

func extractTables(content string, pattern *regexp.Regexp) (string, string) {
	locations := pattern.FindAllStringIndex(content, -1)
	if len(locations) == 0 {
		return "", content
	}
	var tables, rest strings.Builder
	start := 0
	for _, loc := range locations {
		rest.WriteString(content[start:loc[0]])
		tables.WriteString(strings.TrimSuffix(content[loc[0]:loc[1]], "\n"))
		tables.WriteByte('\n')
		start = loc[1]
	}
	rest.WriteString(content[start:])
	return tables.String(), rest.String()
}

// Keep whole rows in their original context. Count omitted table lines
// separately, since a single row can represent many events.
func fitTables(tables, label string, budget int) string {
	if analyzer.EstimateTokens(tables) <= budget {
		return tables
	}
	const notice = "[... %d %s table lines omitted ...]\n"
	remaining := strings.Count(tables, "\n")
	budget -= analyzer.EstimateTokens(fmt.Sprintf(notice, remaining, label)) + 1
	if budget < 0 {
		return ""
	}
	end := 0
	for line := range strings.Lines(tables) {
		budget -= analyzer.EstimateTokens(line) + 1
		if budget < 0 {
			break
		}
		end += len(line)
		remaining--
	}
	return tables[:end] + fmt.Sprintf(notice, remaining, label)
}

// Require an HTTP method so filesystem diagnostics stay in the log. Read
// the status only immediately after the request or chi's client field.
var traversalRequest = regexp.MustCompile(`(?i)^(?:[^"\n]*\] |\d{4}/\d\d/\d\d \d\d:\d\d:\d\d )?"?` +
	`(?:GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS) ((?:https?://|/)[^"\s]*)` +
	`(?: HTTP/[\d.]+)?"?(?: from \S+ -)?(?: ([1-5]\d\d)(?:\s|$))?`)

// Logwatch occurrence counts belong to the enclosing response heading.
var traversalAggregate = regexp.MustCompile(`:[ \t]+\d+[ \t]+Time(?:s|\(s\))?$`)

func parseTraversalRequest(line string) (status string, ok bool) {
	m := traversalRequest.FindStringSubmatch(line)
	if m == nil || !traversalPath.MatchString(m[1]) {
		return "", false
	}
	return m[2], true
}

func hasTraversalRequest(content string) bool {
	if traversalPath.MatchString(content) {
		for line := range strings.Lines(content) {
			if _, ok := parseTraversalRequest(strings.TrimSpace(line)); ok {
				return true
			}
		}
	}
	return false
}

type probeGroup struct {
	count   int
	example string
}

// Keep a bounded set of requests separate from application errors and audit
// events. A burst of distinct query strings must not consume the whole prompt.
func traversalEvidence(content string, budget int) (string, string) {
	if budget <= 0 || !traversalPath.MatchString(content) {
		return "", content
	}
	groups := make(map[string]probeGroup)
	var requests, rest strings.Builder
	overflow := false
	for line := range strings.Lines(content) {
		trimmed := strings.TrimSpace(line)
		status, ok := parseTraversalRequest(trimmed)
		if !ok || traversalAggregate.MatchString(trimmed) {
			rest.WriteString(line)
			continue
		}
		if status == "" {
			status = "unknown"
		}
		group := groups[status]
		group.count++
		if group.example == "" || len(line) < len(group.example) {
			group.example = line
		}
		groups[status] = group
		overflow = overflow || (requests.Len()+len(line))/4 > budget
		if !overflow {
			requests.WriteString(line)
		}
	}
	if len(groups) == 0 {
		return "", content
	}
	if all := strings.TrimSuffix(requests.String(), "\n") + "\n"; !overflow && analyzer.EstimateTokens(all) <= budget {
		return all, rest.String()
	}
	return summarizeProbes(groups, budget), rest.String()
}

func summarizeProbes(groups map[string]probeGroup, budget int) string {
	statuses := slices.Sorted(maps.Keys(groups))
	var counts strings.Builder
	counts.WriteString("Traversal request lines by HTTP status (examples included):")
	total := 0
	for _, status := range statuses {
		total += groups[status].count
		fmt.Fprintf(&counts, " %s=%d", status, groups[status].count)
	}
	counts.WriteByte('\n')
	summary := counts.String()
	if analyzer.EstimateTokens(summary) > budget {
		summary = fmt.Sprintf("Traversal request lines: %d\n", total)
		if analyzer.EstimateTokens(summary) > budget {
			return ""
		}
	}
	// Visit statuses in order so rejections cannot crowd out later 2xx examples.
	var evidence strings.Builder
	evidence.WriteString(summary)
	budget -= analyzer.EstimateTokens(summary) + 1
	for _, status := range statuses {
		example := groups[status].example
		if len(example)/4 > budget {
			continue
		}
		example = strings.TrimSuffix(example, "\n") + "\n"
		if cost := analyzer.EstimateTokens(example) + 1; cost <= budget {
			evidence.WriteString(example)
			budget -= cost
		}
	}
	return evidence.String()
}
