// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package ocms

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/olegiv/logwatch-ai-go/internal/analyzer"
)

// Match chi access lines and slog messages at their actual positions. Text in
// a query string or a request ID must not count as a submission outcome.
var (
	formPOST = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d (?:\[([^\]]*)\] )?"POST ` +
		`(?:https?://[^/? ]+)?/(?:([a-z0-9][a-z0-9-]{0,8}[a-z0-9])/)?forms/([^/? ]+)/?(?:\?[^ ]*)? HTTP/[\d.]+" from [^ ]+ - (\d{3})(?: |$)`)
	formMessage  = regexp.MustCompile(`^time=\S+ level=\w+ msg="(form submission rejected|form submission saved|failed to save form submission)" `)
	formDecision = regexp.MustCompile(`^(?:(?:error_type|sqlite_code)=\S+ )?form_id=\d+ form_slug=([a-zA-Z0-9_-]+) request_id=([^"\s=]+)(?: reason=([a-z_]+))?$`)
)

func publicFormPOST(line string) (id, slug, status string) {
	m := formPOST.FindStringSubmatch(line)
	if m == nil {
		return "", "", ""
	}
	switch m[2] {
	case "admin", "api", "account", "oauth":
		return "", "", ""
	}
	// An unusable request ID still leaves the route and HTTP status observable.
	id = m[1]
	if strings.IndexFunc(id, unicode.IsSpace) >= 0 || strings.ContainsAny(id, "\"=") {
		id = ""
	}
	return id, m[3], m[4]
}

// WithFormEvidence returns a per-run copy. Only counts cross into prompt
// instructions. Neither access IDs nor arbitrary log text are interpolated.
func (p PromptBuilder) WithFormEvidence(content string) *PromptBuilder {
	p.formEvidence = formOutcomes(content)
	return &p
}

type formRequest struct {
	slug, decision, reason string
	accesses               int
	ambiguous              bool
}

func formOutcomes(content string) string {
	if !strings.Contains(content, "/forms/") {
		return ""
	}
	requests := make(map[string]*formRequest)
	unknown := 0
	for line := range strings.Lines(content) {
		id, slug, status := publicFormPOST(strings.TrimRight(line, "\r\n"))
		if status != "200" {
			continue
		}
		unknown++
		if id != "" {
			requests[id] = &formRequest{slug: slug}
		}
	}
	if unknown == 0 {
		return ""
	}
	matchFormDecisions(content, requests)
	var rejected, captcha, saved, failed int
	for _, r := range requests {
		if r.accesses != 1 || r.ambiguous {
			continue
		}
		switch r.decision {
		case "form submission rejected":
			rejected++
			if r.reason == "captcha_missing" || r.reason == "captcha_invalid" {
				captcha++
			}
		case "form submission saved":
			saved++
		case "failed to save form submission":
			failed++
		default:
			continue
		}
		unknown--
	}
	return fmt.Sprintf("Current public form HTTP 200 POSTs before compression (unique request ID and slug matches): unknown=%d rejected=%d captcha_missing_or_invalid=%d saved=%d write_errors=%d. CAPTCHA rejections are a subset of rejected. Do not add examples or infer outcomes for unmatched requests.\n",
		unknown, rejected, captcha, saved, failed)
}

// Check reuse across all routes, including lines that will later be
// removed by compression. An outcome can precede its access line.
func matchFormDecisions(content string, requests map[string]*formRequest) {
	for line := range strings.Lines(content) {
		if access := accessID.FindStringSubmatch(line); access != nil {
			if r := requests[access[1]]; r != nil {
				r.accesses++
				r.ambiguous = r.ambiguous || strings.Contains(line, " (occurred ")
			}
			continue
		}
		msg := formMessage.FindStringSubmatch(line)
		if msg == nil {
			continue
		}
		detail := strings.TrimRight(line[len(msg[0]):], "\r\n")
		fields := formDecision.FindStringSubmatch(detail)
		if fields == nil {
			// A second, malformed or grouped decision for an ID also
			// prevents a unique match. Never infer its outcome.
			invalidateFormDecisions(detail, requests)
			continue
		}
		if r := requests[fields[2]]; r != nil {
			hasWrongReason := (msg[1] == "form submission rejected") != (fields[3] != "")
			r.ambiguous = r.ambiguous || r.decision != "" || r.slug != fields[1] || hasWrongReason
			r.decision, r.reason = msg[1], fields[3]
		}
	}
}

func invalidateFormDecisions(detail string, requests map[string]*formRequest) {
	for field := range strings.FieldsSeq(detail) {
		id, ok := strings.CutPrefix(field, "request_id=")
		if !ok {
			continue
		}
		// A quoted slog field can contradict a match, never establish one.
		if strings.HasPrefix(id, `"`) {
			if value, err := strconv.Unquote(id); err == nil {
				id = value
			}
		}
		if r := requests[id]; r != nil {
			r.ambiguous = true
		}
	}
}

type formCounts struct {
	posts, limited, serverErrors                                     int
	saved, rejected, honeypots, captcha, verifierErrors, writeErrors int
}

func (c *formCounts) record(line string) bool {
	if _, _, status := publicFormPOST(line); status != "" {
		c.posts++
		switch {
		case status == "429":
			c.limited++
		case status[0] == '5':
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
