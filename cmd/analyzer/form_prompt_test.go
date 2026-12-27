// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/olegiv/logwatch-ai-go/internal/config"
)

func TestCIDRGuidanceBeforeTraversalCompression(t *testing.T) {
	const denied = `time=2026-12-25T08:15:10Z level=WARN msg="API key auth blocked by global source CIDR policy" ip=192.0.2.1 path=/api/v2/auth request_id=test/1`
	const success = `2026/12/25 08:15:10 [test/1] "GET /api/v2/auth HTTP/1.1" from 192.0.2.1 - 200 114B in 1ms`
	const other = `2026/12/25 08:15:11 [test/1] "GET /?file=../../private.txt HTTP/1.1" from 192.0.2.1 - 403 14B in 1ms`
	const short = `2026/12/25 08:15:12 [test/2] "GET /../x HTTP/1.1" from 192.0.2.1 - 403 14B in 1ms`
	cfg := &config.Config{LogSourceType: "ocms", EnablePreprocessing: true, AIMaxTokens: 1000}
	src, err := createLogSource(cfg)
	if err != nil {
		t.Fatal(err)
	}
	provider := &mockProvider{providerName: "offline", modelInfo: map[string]any{"context_limit": 8000}}
	for _, tc := range []struct {
		name, extra string
		conflict    bool
	}{
		{"reused on omitted route", other + "\n", false},
		{"unique protected request", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := denied + "\n" + success + "\n" + tc.extra + strings.Repeat(short+"\n", 400)
			result, err := preparePromptForAnalysis(t.Context(), cfg, provider, src, src.PromptBuilder.GetSystemPrompt(nil), raw, "", nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			logs := result.LogContent
			if !strings.Contains(logs, denied) || !strings.Contains(logs, success) || strings.Contains(logs, other) || strings.Count(logs, short) != 1 {
				t.Fatal("expected a protected pair and only the shortest traversal example")
			}
			if strings.Contains(result.UserPrompt, "Report the protected request conflict") != tc.conflict {
				t.Errorf("wrong CIDR guidance after compression, want conflict=%t", tc.conflict)
			}
		})
	}
}

func TestFormEvidenceAcrossPromptFits(t *testing.T) {
	const post = `2026/12/26 %02d:00:00 [test/%d] "POST /forms/contact HTTP/1.1" from 192.0.2.1 - 200 120B in 1ms`
	const rejection = `time=2026-12-26T23:00:00Z level=INFO msg="form submission rejected" form_id=1 form_slug=contact request_id=test/23 reason=captcha_missing`
	const policy = `time=2026-12-26T00:00:00Z level=WARN msg="production security warning: OCMS_REQUIRE_FORM_CAPTCHA is disabled"`
	const outbound = `time=2026-12-26T00:00:00Z level=WARN msg="production security warning: OCMS_REQUIRE_HTTPS_OUTBOUND is disabled"`
	const history = "Prior report claimed successful spam delivery"
	for _, tc := range []struct {
		name     string
		unknown  int
		rejected bool
		compress bool
	}{
		{"mixed window", 9, true, true},
		{"three routine posts", 3, false, true},
		{"single routine post", 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw strings.Builder
			raw.WriteString(policy + "\n" + outbound + "\n")
			for i := range tc.unknown {
				fmt.Fprintf(&raw, post+"\n", i, i)
			}
			if tc.rejected {
				raw.WriteString(rejection + "\n" + fmt.Sprintf(post, 23, 23) + "\n")
			}
			if tc.compress {
				raw.WriteString(strings.Repeat("routine access\n", 4000))
				raw.WriteString(strings.Repeat("x", 20000) + "\n")
			}
			cfg := &config.Config{LogSourceType: "ocms", EnablePreprocessing: true, AIMaxTokens: 1000}
			src, err := createLogSource(cfg)
			if err != nil {
				t.Fatal(err)
			}
			system := src.PromptBuilder.GetSystemPrompt(nil)
			calls := 0
			provider := &mockPromptTokenCounter{
				mockProvider: &mockProvider{providerName: "Anthropic", modelInfo: map[string]any{"context_limit": 15000}},
				countFunc: func(_, _ string) (int, error) {
					calls++
					if calls == 2 && tc.compress {
						return 18000, nil
					}
					return 2000, nil
				},
			}
			result, err := preparePromptForAnalysis(t.Context(), cfg, provider, src, system, raw.String(), history, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.compress && (calls != 3 || !strings.Contains(result.LogContent, "Public form lines")) {
				t.Fatal("expected two compression passes")
			}
			for _, line := range []string{policy, outbound, history} {
				if strings.Count(result.UserPrompt, line) != 1 {
					t.Errorf("missing or duplicated independent evidence or history")
				}
			}
			if strings.Contains(result.LogContent, rejection) != tc.rejected {
				t.Error("wrong rejection evidence")
			}
			rejected := 0
			if tc.rejected {
				rejected = 1
			}
			want := fmt.Sprintf("unknown=%d rejected=%d captcha_missing_or_invalid=%d saved=0 write_errors=0", tc.unknown, rejected, rejected)
			if !strings.Contains(result.UserPrompt, want) {
				t.Errorf("missing pre-compression counts %s", want)
			}
			for _, rule := range []string{"per-form CAPTCHA", "outbound", "routine anonymous POSTs", "delivery failures", "abusive saves"} {
				if !strings.Contains(system, rule) {
					t.Errorf("missing rule %q", rule)
				}
			}
		})
	}
}
