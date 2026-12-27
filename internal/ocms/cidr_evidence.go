// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package ocms

import (
	"regexp"
	"strings"

	"github.com/olegiv/logwatch-ai-go/internal/analyzer"
)

var (
	accessID  = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d \[([^\] ]+)\] "\S+ \S+ HTTP/[\d.]+" from \S+ - \d{3}(?:\s|$)`)
	apiAccess = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d (?:\[([^\] ]+)\] )?"(GET|POST|PUT|PATCH|DELETE) ` +
		`(?:https?://[^/? ]+)?(/api/v2/[^? ]+)(?:\?[^ ]*)? HTTP/[\d.]+" from ([^ ]+) - (\d{3})(?: |$)`)
	policyMessage = regexp.MustCompile(`^time=\S+ level=\w+ msg="API key auth blocked[^"]*" `)
	sentinelBan   = regexp.MustCompile(`(?m)^time=\S+ level=\w+ msg="(?:blocked banned IP|IP auto-banned by Sentinel)" `)
	cidrDenial    = regexp.MustCompile(`^time=\S+ level=WARN msg="API key auth blocked by global source CIDR policy" ip=(\S+) path=(\S+) request_id=(\S+)$`)
)

// Keep the original source, status and request ID together. Generic numeric
// deduplication can otherwise show only a 401 when a second request got 200.
// If public reads fill the budget, retry with just protected routes and
// policy decisions. Everything else still goes through ordinary compression.
func cidrEvidence(content string, budget int) (evidence, remaining string) {
	if !strings.Contains(content, "/api/v2/") {
		return "", content
	}
attempt:
	for _, protectedOnly := range []bool{false, true} {
		var kept, other strings.Builder
		for line := range strings.Lines(content) {
			if keepCIDRLine(line, protectedOnly) {
				kept.WriteString(line)
				if kept.Len()/4 > budget {
					continue attempt
				}
			} else {
				other.WriteString(line)
			}
		}
		if kept.Len() == 0 {
			return "", content
		}
		evidence = "API and security log lines (verbatim):\n" + kept.String() + "\n"
		if analyzer.EstimateTokens(evidence) <= budget {
			return evidence, other.String()
		}
	}
	return "", content
}

func keepCIDRLine(line string, protectedOnly bool) bool {
	if policyMessage.MatchString(line) || sentinelBan.MatchString(line) {
		return !protectedOnly || !strings.Contains(line, " path=/api/v2/schemas/")
	}
	m := apiAccess.FindStringSubmatch(line)
	return m != nil && (!protectedOnly || requiresKey(m[2], m[3]))
}

// The access pattern admits only GET and the four API write methods.
func requiresKey(method, path string) bool {
	return method != "GET" || path == "/api/v2/auth"
}

// Only index denials with explicit request IDs. Production warnings can
// lack the ID, and one client can make many requests in a second.
type denial struct {
	ip, path                  string
	seen, conflict, ambiguous bool
}

func indexedDenials(content string) map[string]*denial {
	byID := make(map[string]*denial)
	if !strings.Contains(content, " request_id=") {
		return byID
	}
	for line := range strings.Lines(content) {
		d := cidrDenial.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if d == nil {
			continue
		}
		if prior := byID[d[3]]; prior != nil {
			prior.ambiguous = true
			continue
		}
		byID[d[3]] = &denial{ip: d[1], path: d[2]}
	}
	return byID
}

func cidrGuidance(content string) string {
	if !strings.Contains(content, "/api/v2/") {
		return ""
	}
	denials := indexedDenials(content)
	var hasAccess, hasSuccess bool
	for line := range strings.Lines(content) {
		m := apiAccess.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if m == nil {
			if other := accessID.FindStringSubmatch(line); other != nil && denials[other[1]] != nil {
				denials[other[1]].ambiguous = true
			}
			continue
		}
		hasAccess = true
		id, method, path, ip, status := m[1], m[2], m[3], m[4], m[5]
		success := status[0] == '2' && requiresKey(method, path)
		hasSuccess = hasSuccess || success
		if d := denials[id]; d != nil {
			d.ambiguous = d.ambiguous || d.seen || strings.Contains(line, " (occurred ")
			d.seen = true
			d.conflict = success && d.ip == ip && d.path == path
		}
	}
	if !hasAccess {
		return ""
	}
	common := "Treat public schema 200s, /api/v2/auth 401s and Sentinel bans as expected controls. A 403 without ban evidence has unknown cause. " +
		"Omit CIDR findings and policy reviews based on those events. Keep independent incidents.\n"
	if !sentinelBan.MatchString(content) {
		common = "Public schema 200s and /api/v2/auth 401s are expected. No explicit Sentinel ban record was detected. " +
			"Leave any 403 cause unknown. Omit CIDR findings and policy reviews based on those events. Keep independent incidents.\n"
	}
	for _, d := range denials {
		if d.conflict && !d.ambiguous {
			return common + "A protected 2xx and a CIDR denial share a request ID, IP and path in these logs. " +
				"Report the protected request conflict in criticalIssues unless the ID is ambiguous.\n"
		}
	}
	if hasSuccess {
		return common + "A successful protected request alone is normal. No unambiguous CIDR conflict was identified. " +
			"Do not infer a unique match from compressed examples. Require independent evidence that its source was denied.\n"
	}
	return common + "No protected request success was identified in the parsed access lines. " +
		"If the only activity is public reads and denials, return \"criticalIssues\": [], \"warnings\": [], \"recommendations\": [] with no status downgrade.\n"
}
