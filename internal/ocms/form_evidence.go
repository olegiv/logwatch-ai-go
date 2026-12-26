// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package ocms

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/olegiv/logwatch-ai-go/internal/analyzer"
)

// Match chi access lines and slog messages at their actual positions. Text in
// a query string or a request ID must not count as a submission outcome.
var (
	formPOST = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d (?:\[[^\]]+\] )?"POST ` +
		`(?:https?://[^/? ]+)?/(?:([a-z0-9][a-z0-9-]{0,8}[a-z0-9])/)?forms/[^/? ]+/?(?:\?[^ ]*)? HTTP/[\d.]+" from [^ ]+ - (\d{3}) `)
	formMessage = regexp.MustCompile(`^time=\S+ level=\w+ msg="(form submission rejected|form submission saved|failed to save form submission)" `)
)

type formCounts struct {
	posts, limited, serverErrors                                     int
	saved, rejected, honeypots, captcha, verifierErrors, writeErrors int
}

func (c *formCounts) record(line string) bool {
	if match := formPOST.FindStringSubmatch(line); match != nil {
		// Private routes must never inherit public form assumptions.
		switch match[1] {
		case "admin", "api", "account", "oauth":
			return false
		}
		c.posts++
		switch {
		case match[2] == "429":
			c.limited++
		case match[2][0] == '5':
			c.serverErrors++
		}
		return true
	}
	match := formMessage.FindStringSubmatch(line)
	if match == nil {
		return false
	}
	switch match[1] {
	case "form submission saved":
		c.saved++
	case "failed to save form submission":
		c.writeErrors++
	case "form submission rejected":
		c.rejected++
		switch {
		case strings.HasSuffix(line, " reason=honeypot"):
			c.honeypots++
		case strings.HasSuffix(line, " reason=captcha_missing"), strings.HasSuffix(line, " reason=captcha_invalid"):
			c.captcha++
		case strings.HasSuffix(line, " reason=captcha_verification_failed"):
			c.verifierErrors++
		}
	}
	return true
}

// Generic deduplication normalizes numbers, including request IDs and HTTP
// statuses. Keep ordinary form traffic intact. On a flood reserve only a
// bounded summary and leave all lines available to the normal compressor.
func formEvidence(content string, budget int) (evidence, remaining string) {
	if !strings.Contains(content, "/forms/") && !strings.Contains(content, "form submission") {
		return "", content
	}
	var counts formCounts
	var forms, other strings.Builder
	for line := range strings.Lines(content) {
		if counts.record(strings.TrimRight(line, "\r\n")) {
			forms.WriteString(line)
		} else {
			other.WriteString(line)
		}
	}
	if forms.Len() == 0 {
		return "", content
	}
	evidence = "Public form lines (verbatim):\n" + forms.String() + "\n"
	if analyzer.EstimateTokens(evidence) <= budget {
		return evidence, other.String()
	}

	evidence = fmt.Sprintf("Public form line counts before compression (all forms, includes examples below): POST=%d 429=%d 5xx=%d saved=%d rejected=%d honeypot=%d captcha_missing_or_invalid=%d verifier_errors=%d write_errors=%d\n",
		counts.posts, counts.limited, counts.serverErrors, counts.saved, counts.rejected, counts.honeypots, counts.captcha, counts.verifierErrors, counts.writeErrors)
	if analyzer.EstimateTokens(evidence) > budget {
		return "", content
	}
	return evidence, content
}
