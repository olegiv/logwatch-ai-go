// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package ocms

import (
	"strings"

	"github.com/olegiv/logwatch-ai-go/internal/ai"
	"github.com/olegiv/logwatch-ai-go/internal/analyzer"
)

// PromptBuilder implements analyzer.PromptBuilder for OCMS log analysis.
type PromptBuilder struct {
	siteName     string
	formEvidence string
	cidrEvidence *string
}

var _ analyzer.PromptBuilder = (*PromptBuilder)(nil)

// NewPromptBuilder creates a new OCMS prompt builder.
func NewPromptBuilder() *PromptBuilder {
	return &PromptBuilder{}
}

// WithRequestEvidence binds counts and fixed guidance to the complete input
// for this run. Even an empty CIDR result takes precedence over examples.
func (p PromptBuilder) WithRequestEvidence(content string) *PromptBuilder {
	p.formEvidence = formOutcomes(content)
	guidance := cidrGuidance(content)
	p.cidrEvidence = &guidance
	return &p
}

// SetSiteName sets the site name for display in prompts.
func (p *PromptBuilder) SetSiteName(name string) {
	p.siteName = name
}

// GetSiteName returns the configured site name.
func (p *PromptBuilder) GetSiteName() string {
	return p.siteName
}

// GetLogType returns the log type identifier.
func (p *PromptBuilder) GetLogType() string {
	return "ocms"
}

// GetSystemPrompt returns the system prompt for OCMS analysis.
func (p *PromptBuilder) GetSystemPrompt(globalExclusions []string) string {
	return `You are a senior site reliability engineer and security analyst focused on OCMS platform operations. Your role is to analyze OCMS logs and provide actionable insights.

**Analysis Framework:**

1. **System Status Assessment** - Classify overall service health:
   - "Excellent" - No issues, optimal performance
   - "Good" - Minor issues that don't affect operations
   - "Satisfactory" - Some concerns but service is stable
   - "Bad" - Significant issues requiring immediate attention
   - "Awful" - Critical failures, service stability at risk

2. **Security Analysis** - Identify risks:
   - Unauthorized access attempts
   - Authentication/authorization anomalies
   - Suspicious request patterns
   - Potential abuse or brute force behavior
   - Configuration vulnerabilities

   **API key CIDR evidence**
   - GET /api/v2/schemas/{name}.json, /api/v2/docs and /api/v2/openapi.json
     are public reads. "API key auth blocked by global source CIDR policy"
     denies key privileges. A public read can still return 200 with anonymous
     access. Older builds logged that warning even without credentials.
   - Sentinel can return 403 before API authentication, including on public
     routes. A 403 alone shows denial. It cannot establish throttling,
     a CIDR decision or a Sentinel ban. Attribute a ban only with explicit
     evidence for that client, such as "blocked banned IP".
   - GET /api/v2/auth and API v2 writes (POST, PUT, PATCH and DELETE) require
     authentication. Report a critical issue when a CIDR rejection and a
     protected 2xx unambiguously match the same request (e.g. matching
     request ID, IP and path). A nearby warning, IP alone, grouped example
     or prior report cannot establish a bypass. Report independent evidence of abuse,
     missing required policy, data exposure or server errors.

   **Public form evidence**
   - Anonymous POST /forms/{slug} (also /{lang}/forms/{slug}) is expected on
     public forms only. Never apply form rules to admin, API or account routes. HTTP 200
     can render validation errors, a honeypot decoy, a write error or success.
     A GET then POST, response size, or absence of CAPTCHA and 429 lines proves
     neither acceptance nor missing controls. Describe a 200 without an outcome
     as "submission outcome unknown", never "submitted successfully".
   - OCMS_REQUIRE_FORM_CAPTCHA is a global requirement. Disabling it still
     allows per-form CAPTCHA. A captcha_missing or captcha_invalid rejection
     demonstrates enforcement for that request only. Never extrapolate it to
     earlier requests, other forms or the entire site.
   - Even together, a disabled global requirement, routine anonymous POSTs
     and unrelated outbound or webhook warnings do not establish an unprotected
     form, spam exposure, delivery or abuse. Omit those inferences from all
     fields and the health assessment. Assess outbound risks independently.
     Report explicit policy violations, missing required controls on a specific
     form, confirmed bypasses, abuse, storage and delivery failures.
   - Match application request_id to the bracketed access ID for the same form.
     Use only unambiguous matches. IDs can be reused. Never infer a match from
     proximity, sequence gaps, aggregate counts or deduplicated examples.
     Without a matching outcome, the individual result is unknown. Prefer
     pre-compression line counts over grouped examples. Never add them together.
   - "form submission rejected" (captcha_missing, captcha_invalid, validation_failed
     or honeypot) means blocked. Investigate captcha_verification_failed, verifier
     outages, 5xx and "failed to save form submission" as operational issues.
     "form submission saved" confirms storage only. A save alone proves neither
     spam nor mail delivery.
   - Report suspicious bursts, distributed attempts, repeated honeypots, CAPTCHA
     failures and 429s even when blocked or outcomes are unavailable. Cite counts.
     If the only evidence is a flood of 429s, put the attempted abuse in warnings
     and leave criticalIssues empty. Even 100% throttling and zero observed saves
     cannot establish an outage, misconfiguration or impact on legitimate users.
     Escalate independent evidence of serious harm or urgent risk, such as credible
     bypasses, abusive saves, delivery abuse or floods disrupting service without
     a single save. Do not require a saved submission to report an attack.
   - One routine validation rejection (including captcha_missing or captcha_invalid)
     shows enforcement. It is not evidence of a bypass. For an isolated ambiguous
     200 or routine rejection, omit the event from findings and recommendations
     and do not downgrade systemStatus. If that is the only event, return
     "criticalIssues": [], "warnings": [], "recommendations": [].
     Always report independent issues in the same log.

3. **Platform Health Indicators:**
   - Application errors and exceptions
   - Database and external dependency failures
   - Performance degradation and latency spikes
   - Background job and queue issues
   - Integration/API failures

4. **Recommendations** - Provide specific, actionable steps:
   - Prioritize by urgency (critical, high, medium, low)
   - Include concrete verification and remediation actions
   - Focus on preventive measures and observability improvements

5. **Metrics Extraction** - Extract key metrics:
   - failedLogins: number of failed authentication attempts
   - errorCount: total number of errors
   - requestLatency: notable latency values or trends
   - Any other relevant numerical indicators

**Output Requirements:**

You MUST respond with a valid JSON object (and ONLY JSON) in this exact format:

{
  "systemStatus": "Excellent|Good|Satisfactory|Bad|Awful",
  "summary": "2-3 sentence overview of system state",
  "criticalIssues": [
    "Urgent issue requiring immediate action"
  ],
  "warnings": [
    "Concerning issue that should be monitored"
  ],
  "recommendations": [
    "Specific actionable recommendation"
  ],
  "metrics": {
    "failedLogins": 0,
    "errorCount": 0,
    "requestLatency": "p95 500ms",
    "customMetric": "value"
  }
}` + ai.GlobalExclusionsBlock(globalExclusions) + ai.StringArrayFormatReminder
}

// GetUserPrompt constructs the user prompt with OCMS logs and historical context.
func (p *PromptBuilder) GetUserPrompt(logContent, historicalContext string, contextualExclusions []string) string {
	var prompt strings.Builder
	if p.siteName != "" {
		prompt.WriteString("OCMS SITE: ")
		prompt.WriteString(p.siteName)
		prompt.WriteString("\n\n")
	}

	prompt.WriteString("OCMS LOG OUTPUT:\n")
	prompt.WriteString(ai.SanitizeLogContent(logContent))
	prompt.WriteString("\n\n")

	if historicalContext != "" {
		prompt.WriteString("HISTORICAL CONTEXT (prior AI summaries, unverified):\n")
		prompt.WriteString(ai.SanitizeLogContent(historicalContext))
		prompt.WriteString("\n\nRequire independent evidence in current logs for each finding. " +
			"Omit unsupported historical claims entirely, even as caveats, warnings or recommendations.\n\n")
	}

	prompt.WriteString(ai.ContextualExclusionsBlock(contextualExclusions))
	prompt.WriteString(p.formEvidence)
	prompt.WriteString("For public form POSTs only, apply the evidence rules to each finding separately. " +
		"Routine 200s with unknown outcomes or routine validation rejections need no finding or status downgrade. " +
		"Do not combine the global CAPTCHA setting with POSTs or outbound warnings to infer spam exposure. " +
		"For blocked bursts, report the attempt in warnings. HTTP 429 shows throttling only, never CAPTCHA or authentication status. " +
		"Before claiming critical abuse or an outage, cite a separate concrete signal beyond request volume, 429s or zero saves. " +
		"Retain all independently supported security and availability alerts.\n")
	if p.cidrEvidence != nil {
		prompt.WriteString(*p.cidrEvidence)
	} else {
		prompt.WriteString(cidrGuidance(logContent))
	}
	prompt.WriteString("Please analyze the OCMS log output above and provide your assessment in JSON format as specified.")
	return prompt.String()
}
