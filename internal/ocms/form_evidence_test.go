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

func TestFormOutcomesRequireUniqueRawEvidence(t *testing.T) {
	t.Parallel()
	saved := strings.Replace(formSaved, "6881", "6880", 1)
	quoted := strings.Replace(saved, "request_id=host/run-006880", "request_id=\"host/run-006880\"", 1)
	failed := strings.Replace(saved, `"form submission saved"`, `"failed to save form submission" sqlite_code=19`, 1)
	other := strings.Replace(formAccess, "POST http://example.test/forms/contact-us", "GET /news", 1)
	for _, tc := range []struct{ name, raw, want string }{
		{"enforcement", formRejected + "\n" + formAccess, "unknown=0 rejected=1 captcha_missing_or_invalid=1"},
		{"localized", strings.Replace(formAccess, "/forms/", "/de/forms/", 1) + "\n" + saved, "unknown=0 rejected=0 captcha_missing_or_invalid=0 saved=1"},
		{"write error", failed + "\n" + formAccess, "unknown=0 rejected=0 captcha_missing_or_invalid=0 saved=0 write_errors=1"},
		{"verifier outage", strings.Replace(formRejected, "captcha_missing", "captcha_verification_failed", 1) + "\n" + formAccess, "unknown=0 rejected=1 captcha_missing_or_invalid=0"},
		{"wrong ID", formAccess + "\n" + formSaved, "unknown=1"},
		{"missing ID", strings.Replace(formAccess, "[host/run-006880] ", "", 1) + "\n" + formRejected, "unknown=1"},
		{"wrong form", formAccess + "\n" + strings.Replace(formRejected, "contact-us", "different", 1), "unknown=1"},
		{"conflicting outcomes", formAccess + "\n" + formRejected + "\n" + saved, "unknown=1"},
		{"quoted conflict", formAccess + "\n" + formRejected + "\n" + quoted, "unknown=1 rejected=0"},
		{"escaped conflict first", strings.Replace(quoted, "host/", "host\\x2f", 1) + "\n" + formAccess + "\n" + formRejected, "unknown=1 rejected=0"},
		{"quoted alone", formAccess + "\n" + quoted, "unknown=1"},
		{"unrelated quoted decision", formAccess + "\n" + strings.Replace(quoted, "6880", "6881", 1) + "\n" + formRejected, "unknown=0 rejected=1"},
		{"reused on other route", other + "\n" + formAccess + "\n" + formRejected, "unknown=1"},
		{"reused on same route", formAccess + "\n" + formAccess + "\n" + saved, "unknown=2"},
		{"grouped access", formAccess + " (occurred 3 times)\n" + saved, "unknown=1"},
		{"grouped decision", formAccess + "\n" + saved + " (occurred 3 times)", "unknown=1"},
		{"malformed conflict", formAccess + "\n" + saved + "\n" + formRejected + " (occurred 2 times)", "unknown=1"},
		{"contradictory decision", formAccess + "\n" + saved + " reason=honeypot", "unknown=1"},
		{"embedded", formAccess + "\nother message: " + saved, "unknown=1"},
		{"private", strings.Replace(formAccess, "/forms/", "/admin/forms/", 1), ""},
		{"throttled", strings.Replace(formAccess, "200 16309", "429 16309", 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := formOutcomes(tc.raw)
			if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) || strings.Contains(got, "host/run") {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormStatusSurvivesUnusableIDs(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"test id", "test\tid", ""} {
		post := strings.Replace(formAccess, "host/run-006880", id, 1)
		if gotID, slug, status := publicFormPOST(post); gotID != "" || slug != "contact-us" || status != "200" {
			t.Errorf("unusable ID %q changed route or status, or was accepted for matching", id)
		}
		raw := strings.Repeat(formAccess+"\n", 100) + post + "\n" +
			strings.Replace(post, "200 16309", "429 54", 1) + "\n" +
			strings.Replace(post, "200 16309", "503 41", 1) + "\n" +
			strings.Replace(post, "/forms/", "/admin/forms/", 1)
		got, err := NewPreprocessor(500).Process(raw)
		if err != nil || !strings.Contains(got, "POST=103 429=1 5xx=1") {
			t.Errorf("lost public status counts for ID %q", id)
		}
		prompt := NewPromptBuilder().WithRequestEvidence(raw).GetUserPrompt(got, "", nil)
		if !strings.Contains(prompt, "unknown=101 rejected=0") {
			t.Errorf("missing unknown outcome for ID %q", id)
		}
	}
}

func TestFormIncidentsRemainIndependent(t *testing.T) {
	t.Parallel()
	lines := []string{
		formSaved, strings.Replace(formAccess, "6880", "6881", 1),
		`time=2026-12-25T10:39:00Z level=ERROR msg="failed to dispatch webhook event" event=form.submitted`,
		`time=2026-12-25T10:40:00Z level=ERROR msg="active public form missing a required captcha field"`,
		`time=2026-12-25T10:41:00Z level=WARN msg="confirmed abusive saves" count=45`,
		`time=2026-12-25T10:42:00Z level=ERROR msg="failed to save form submission" sqlite_code=19 form_id=1 form_slug=contact-us request_id=host/run-006880`, formAccess,
	}
	raw := strings.Repeat("routine access\n", 1200) + strings.Join(lines, "\n")
	processed, err := NewPreprocessor(2000).Process(raw)
	if err != nil {
		t.Fatal(err)
	}
	prompt := NewPromptBuilder().WithRequestEvidence(raw).GetUserPrompt(processed, "", nil)
	for _, line := range append(lines, "saved=1 write_errors=1") {
		if !strings.Contains(prompt, line) {
			t.Fatal("missing independent form incident or delivery evidence")
		}
	}
}
