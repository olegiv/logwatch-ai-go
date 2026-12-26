// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package ocms

import (
	"fmt"
	"strings"
	"testing"
)

const (
	formAccess   = `2026/12/25 10:38:24 [host/run-006880] "POST http://example.test/forms/contact-us HTTP/1.1" from 192.0.2.1 - 200 16309B in 6ms`
	formRejected = `time=2026-12-25T10:38:24Z level=INFO msg="form submission rejected" form_id=1 form_slug=contact-us request_id=host/run-006880 reason=captcha_missing`
	formSaved    = `time=2026-12-25T10:38:24Z level=INFO msg="form submission saved" form_id=1 form_slug=contact-us request_id=host/run-006881`
)

func TestPublicFormPrompt(t *testing.T) {
	t.Parallel()
	p := NewPromptBuilder()
	system := p.GetSystemPrompt(nil)
	for _, rule := range []string{
		"Anonymous POST /forms/{slug}", "individual result is unknown",
		"request_id", "captcha_missing", "captcha_invalid", "validation_failed",
		"honeypot", "confirms storage only", "429s even when blocked",
		"abusive saves", "floods", "routine rejection", "Always report independent issues",
	} {
		if !strings.Contains(system, rule) {
			t.Errorf("missing form triage instruction %q", rule)
		}
	}
	// The only live observation is a 200. Keep the historical claim out of
	// current evidence, even when it appears to describe the same request.
	const history = "Unresolved: contact form accepted spam without CAPTCHA"
	prompt := p.GetUserPrompt(formAccess, history, nil)
	current, prior, ok := strings.Cut(prompt, "HISTORICAL CONTEXT (prior AI summaries, unverified)")
	if !ok || !strings.Contains(current, formAccess) || strings.Contains(current, history) ||
		strings.Contains(current, "form submission saved") || !strings.Contains(prior, history) ||
		!strings.Contains(prior, "Require independent evidence in current logs") {
		t.Fatalf("historical claim mixed with current facts: %s", prompt)
	}
	withoutHistory := p.GetUserPrompt(formAccess, "", nil)
	if !strings.Contains(withoutHistory, "For public form POSTs only") ||
		!strings.Contains(withoutHistory, "report the attempt in warnings") ||
		strings.Contains(withoutHistory, "HISTORICAL CONTEXT") {
		t.Fatal("public form guidance must also apply without historical context")
	}
}

func TestFormLinesSurviveCompression(t *testing.T) {
	t.Parallel()
	lines := []string{
		formRejected, formAccess, formSaved, strings.Replace(formAccess, "6880", "6881", 1),
		strings.NewReplacer("6880", "6882", "200 16309B", "429 54B").Replace(formAccess),
	}
	const unrelated = "ERROR database locked on unrelated route"
	input := strings.Repeat("routine access\n", 2000) + unrelated + "\n" + strings.Join(lines, "\n")
	p := NewPreprocessor(3000)
	if !p.ShouldProcess(input, 3000) {
		t.Fatal("fixture must exceed the budget")
	}
	got, err := p.Process(input)
	if err != nil || p.EstimateTokens(got) > 3000 {
		t.Fatalf("compression: %v, tokens=%d", err, p.EstimateTokens(got))
	}
	prompt := NewPromptBuilder().GetUserPrompt(got, "", nil)
	for _, line := range append(lines, unrelated) {
		if strings.Count(prompt, line) != 1 {
			t.Fatalf("want one copy of %q in %q", line, prompt)
		}
	}
}

func TestFormFloodPreservesAbuseAndErrorCounts(t *testing.T) {
	t.Parallel()
	var raw strings.Builder
	for i := range 100 {
		fmt.Fprintln(&raw, strings.ReplaceAll(formAccess, "006880", fmt.Sprintf("%06d", i)))
		fmt.Fprintln(&raw, strings.ReplaceAll(formRejected, "006880", fmt.Sprintf("%06d", i)))
	}
	for _, line := range []string{
		formSaved,
		strings.Replace(formRejected, "captcha_missing", "honeypot", 1),
		strings.Replace(formRejected, "captcha_missing", "captcha_verification_failed", 1),
		strings.Replace(formRejected, "captcha_missing", "captcha_invalid", 1),
		strings.Replace(formSaved, "form submission saved", "failed to save form submission", 1),
		strings.NewReplacer("/forms/", "/en/forms/", "200 16309B", "429 54B").Replace(formAccess),
		strings.Replace(formAccess, "200 16309B", "503 41B", 1),
		strings.Replace(formAccess, "/forms/", "/admin/forms/", 1),
		strings.Replace(formAccess, "/forms/", "/articles?path=/forms/", 1),
		strings.Replace(formAccess, "POST", "GET", 1),
		"unrelated log field: " + formSaved,
	} {
		fmt.Fprintln(&raw, line)
	}
	p := NewPreprocessor(100000)
	if got, err := p.Process(raw.String()); err != nil || got != raw.String() {
		t.Fatalf("under-budget evidence changed: %v", err)
	}
	const budget = 500
	got, err := p.ProcessWithBudget(raw.String(), budget)
	if err != nil || p.EstimateTokens(got) > budget {
		t.Fatalf("dynamic compression: %v, tokens=%d", err, p.EstimateTokens(got))
	}
	want := "POST=102 429=1 5xx=1 saved=1 rejected=103 honeypot=1 captcha_missing_or_invalid=101 verifier_errors=1 write_errors=1"
	if !strings.Contains(got, want) {
		t.Fatalf("want %q, got %q", want, got)
	}
}
