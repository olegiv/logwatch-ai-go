// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package ocms

import (
	"strings"
	"testing"
)

func TestCIDRPrompt(t *testing.T) {
	t.Parallel()
	p := NewPromptBuilder()
	system := p.GetSystemPrompt(nil)
	for _, rule := range []string{
		"GET /api/v2/schemas/{name}.json", "anonymous", "API key auth blocked by global source CIDR policy",
		"Sentinel", "403 alone", "GET /api/v2/auth", "POST, PUT, PATCH and DELETE",
		"same request", "independent evidence of abuse",
	} {
		if !strings.Contains(system, rule) {
			t.Errorf("missing CIDR triage instruction %q", rule)
		}
	}
	if strings.Contains(system, "Admin, API and account routes remain protected") {
		t.Error("the form instructions classify public API reads as protected")
	}
	const previous = "Critical: inconsistent CIDR enforcement based on mixed schema responses"
	for _, history := range []string{"", previous} {
		prompt := p.GetUserPrompt(schemaOK, history, nil)
		current, _, _ := strings.Cut(prompt, "HISTORICAL CONTEXT")
		if !strings.Contains(current, schemaOK) || strings.Contains(current, previous) {
			t.Errorf("expected only current schema evidence in log section: %s", prompt)
		}
		if !strings.Contains(prompt, "Public schema") || !strings.Contains(prompt, "No explicit Sentinel ban record") ||
			!strings.Contains(prompt, "protected request") {
			t.Errorf("missing CIDR reminder after log and history: %s", prompt)
		}
	}
}

const (
	schemaOK   = `2026/12/25 08:14:49 [host/run-001] "GET http://example.test/api/v2/schemas/StatusError.json HTTP/1.1" from 192.0.2.1 - 200 222B in 1ms`
	authDenied = `2026/12/25 08:14:50 [host/run-002] "GET /api/v2/auth HTTP/1.1" from 192.0.2.1 - 401 114B in 1ms`
	authOK     = `2026/12/25 08:15:10 [host/run-005] "GET /api/v2/auth HTTP/1.1" from 198.51.100.5 - 200 114B in 1ms`
)

func TestCIDREvidenceSurvivesCompression(t *testing.T) {
	t.Parallel()
	// Only the IPs, statuses, IDs and timestamps differ on each pair.
	// Ordinary numeric deduplication could hide the second response.
	lines := []string{
		`time=2026-12-25T08:14:49Z level=WARN msg="API key auth blocked by global source CIDR policy" ip=192.0.2.1 path=/api/v2/schemas/StatusError.json`,
		schemaOK, authDenied,
		`2026/12/25 08:15:09 [host/run-003] "GET /api/v2/.env HTTP/1.1" from 198.51.100.5 - 403 14B in 1ms`,
		`time=2026-12-25T08:15:09Z level=INFO msg="blocked banned IP" ip=198.51.100.5 path=/api/v2/schemas/StatusError.json`,
		`2026/12/25 08:15:09 [host/run-004] "GET http://example.test/api/v2/schemas/StatusError.json HTTP/1.1" from 198.51.100.5 - 403 222B in 1ms`,
		`time=2026-12-25T08:15:10Z level=WARN msg="API key auth blocked by global source CIDR policy" ip=198.51.100.5 path=/api/v2/auth request_id=host/run-005`,
		authOK, formAccess, "ERROR database unavailable",
	}
	const budget = 4000
	p := NewPreprocessor(budget)
	raw := strings.Repeat("routine access\n", 2000) + strings.Join(lines, "\n")
	if !p.ShouldProcess(raw, budget) {
		t.Fatal("expected compression")
	}
	got, err := p.Process(raw)
	if err != nil || p.EstimateTokens(got) > budget {
		t.Fatalf("compression: %v, tokens=%d", err, p.EstimateTokens(got))
	}
	prompt := NewPromptBuilder().GetUserPrompt(got, "", nil)
	if strings.Contains(prompt, "No explicit Sentinel ban record") {
		t.Fatal("missing observed Sentinel ban")
	}
	if !strings.Contains(prompt, "protected 2xx and a CIDR denial share") {
		t.Fatal("compression lost the independently matched protected request conflict")
	}
	for _, line := range lines {
		if strings.Count(prompt, line) != 1 {
			t.Errorf("want one copy of %q", line)
		}
	}
}

func TestCIDRGuidanceRequiresMatchingProtectedRequest(t *testing.T) {
	t.Parallel()
	const denied = `time=2026-12-25T08:15:10Z level=WARN msg="API key auth blocked by global source CIDR policy" ip=198.51.100.5 path=/api/v2/auth request_id=host/run-005`
	const match = "protected 2xx and a CIDR denial share"
	const schema = "/api/v2/schemas/UploadBatchOutputBody.json"
	for _, tc := range []struct {
		name, logs string
		conflict   bool
	}{
		{"protected success", denied + "\n" + authOK, true},
		{"protected write", strings.NewReplacer("GET ", "PATCH ", "/api/v2/auth", "/api/v2/pages/12", "200 ", "204 ").Replace(authOK + "\n" + denied), true},
		{"query on protected path", denied + "\n" + strings.Replace(authOK, "/auth ", "/auth?check=yes ", 1), true},
		{"public schema even with same ID", strings.ReplaceAll(denied+"\n"+authOK, "/api/v2/auth", schema), false},
		{"Sentinel denial", denied + "\n" + strings.Replace(authOK, "200 ", "403 ", 1), false},
		{"missing ID", strings.TrimSuffix(denied, " request_id=host/run-005") + "\n" + authOK, false},
		{"different ID", strings.Replace(denied, "005", "006", 1) + "\n" + authOK, false},
		{"different IP", strings.Replace(denied, "198.51.100.5", "192.0.2.1", 1) + "\n" + authOK, false},
		{"different path", strings.Replace(denied, "/api/v2/auth", schema, 1) + "\n" + authOK, false},
		{"query is not a route", denied + "\n" + strings.Replace(authOK, "/api/v2/auth", "/?next=/api/v2/auth", 1), false},
		{"ambiguous access ID", denied + "\n" + authOK + "\n" + strings.Replace(authOK, "200 ", "401 ", 1), false},
		{"ambiguous denial ID", denied + "\n" + denied + "\n" + authOK, false},
		{"grouped example", denied + "\n" + authOK + " (occurred 5 times)", false},
		{"embedded message", "unrelated field: " + denied + "\n" + authOK, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := NewPromptBuilder().GetUserPrompt(tc.logs, "", nil)
			if strings.Contains(got, match) != tc.conflict {
				t.Errorf("expected conflict=%t for %s", tc.conflict, tc.logs)
			}
		})
	}
	if strings.Contains(NewPromptBuilder().GetUserPrompt(authOK, denied, nil), match) {
		t.Error("historical claims must never supply current CIDR evidence")
	}
}

func TestSchemaFloodKeepsProtectedResponses(t *testing.T) {
	t.Parallel()
	const warn = `time=2026-12-25T08:14:49Z level=WARN msg="API key auth blocked by global source CIDR policy" ip=192.0.2.1 path=/api/v2/schemas/StatusError.json`
	raw := strings.Repeat(warn+"\n"+schemaOK+"\n", 100) + authDenied + "\n" + authOK
	p := NewPreprocessor(100000)
	if got, err := p.Process(raw); err != nil || got != raw {
		t.Fatalf("under-budget log changed: %v", err)
	}
	const budget = 700
	got, err := p.ProcessWithBudget(raw, budget)
	if err != nil || p.EstimateTokens(got) > budget {
		t.Fatalf("compression: %v, tokens=%d", err, p.EstimateTokens(got))
	}
	for _, line := range []string{schemaOK, warn, authDenied, authOK} {
		if strings.Count(got, line) != 1 {
			t.Errorf("missing or duplicated evidence for %q", line)
		}
	}
}
