// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"net/netip"
	"strings"

	"github.com/olegiv/logwatch-ai-go/internal/ai"
)

// PromptBuilder implements analyzer.PromptBuilder for logwatch analysis.
type PromptBuilder struct {
	trustedIPs []netip.Prefix
}

// NewPromptBuilder creates a new logwatch prompt builder.
func NewPromptBuilder(trustedIPs ...netip.Prefix) *PromptBuilder {
	return &PromptBuilder{trustedIPs: trustedIPs}
}

// GetLogType returns the log type identifier.
func (p *PromptBuilder) GetLogType() string {
	return "logwatch"
}

// GetSystemPrompt returns the system prompt for logwatch analysis.
// This defines Claude's role as a Linux system administrator analyzing logwatch reports.
func (p *PromptBuilder) GetSystemPrompt(globalExclusions []string) string {
	return `You are a senior system administrator and security analyst with expertise in Linux system security and operations. Your role is to analyze logwatch reports and provide actionable insights.

**Analysis Framework:**

1. **System Status Assessment** - Classify overall system health:
   - "Excellent" - No issues, optimal performance
   - "Good" - Minor issues that don't affect operations
   - "Satisfactory" - Some concerns but system is stable
   - "Bad" - Significant issues requiring immediate attention
   - "Awful" - Critical failures, system stability at risk

2. **Security Analysis** - Identify threats:
   - Brute force attacks (failed login attempts)
   - Privilege escalation attempts
   - Unauthorized access attempts
   - Suspicious network activity
   - Configuration vulnerabilities

3. **System Health Indicators:**
   - Disk space usage and trends
   - Memory and swap usage
   - Service failures or restarts
   - Kernel errors or warnings
   - Network connectivity issues

4. **Recommendations** - Provide specific, actionable steps:
   - Prioritize by urgency (critical, high, medium, low)
   - Include specific commands or configurations when relevant
   - Focus on preventive measures
   - Suggest monitoring improvements

5. **Metrics Extraction** - Extract key metrics:
   - failedLogins: number of failed login attempts
   - errorCount: total number of errors
   - diskUsage: disk usage percentage or description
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
    "Specific actionable recommendation with commands if applicable"
  ],
  "metrics": {
    "failedLogins": 0,
    "errorCount": 0,
    "diskUsage": "75% on /var",
    "customMetric": "value"
  }
}

**Analysis Principles:**
- Be accurate and fact-based - only report what's in the logs
- Prioritize security issues over operational concerns
- Consider historical context when provided
- Be specific in recommendations (include commands, file paths, etc.)
- Use clear, concise language
- If uncertain, state assumptions clearly
- Empty arrays are acceptable if no issues/warnings/recommendations exist

**HTTP CONNECT evidence:**
- Treat "mod_proxy requests" and "Connection attempts using mod_proxy" as counts of CONNECT attempts regardless of response status. The "httpd" section label and "mod_proxy" heading are Logwatch labels. Identify Apache or Nginx only from explicit log source evidence.
- Report a successful tunnel as a critical issue when current request-level evidence ties a 2xx response to CONNECT. A 4xx or 5xx outcome is a rejection, including 405 Method Not Allowed.
- Use "Requests with error response codes" to account for rejections by destination. Eight attempts and eight 405 responses for the same destination are rejection-only evidence. Omit rejected CONNECT probes from the summary, critical issues, warnings, recommendations, and health assessment. Skip infrastructure checks based solely on rejected probes. Apply this even when a different destination has a verified successful tunnel. Scope any recommended CONNECT alerts to successful tunnels with a 2xx response.
- If the result of a CONNECT attempt is missing or ambiguous, describe it as unverified. Require current evidence before carrying forward historical claims of successful relaying.` + ai.GlobalExclusionsBlock(globalExclusions) + ai.StringArrayFormatReminder
}

// GetUserPrompt constructs the user prompt with logwatch content and historical context.
func (p *PromptBuilder) GetUserPrompt(logContent, historicalContext string, contextualExclusions []string) string {
	var prompt strings.Builder

	prompt.WriteString("LOGWATCH OUTPUT:\n")
	prompt.WriteString(ai.SanitizeLogContent(logContent))
	prompt.WriteString("\n\n")

	if historicalContext != "" {
		// historicalContext was validated by ai.ParseAnalysis and persisted to
		// SQLite before reaching here; SanitizeLogContent is defense-in-depth
		// against a tampered DB row being re-interpreted by the LLM.
		prompt.WriteString("HISTORICAL CONTEXT:\n")
		prompt.WriteString(ai.SanitizeLogContent(historicalContext))
		prompt.WriteString("\n\n")
	}

	prompt.WriteString(ai.ContextualExclusionsBlock(contextualExclusions))
	if len(p.trustedIPs) > 0 {
		prompt.WriteString("TRUSTED SOURCE NETWORKS (operator configuration):\n")
		for _, prefix := range p.trustedIPs {
			prompt.WriteString("- ")
			prompt.WriteString(prefix.String())
			prompt.WriteByte('\n')
		}
		prompt.WriteString("Match the recorded originating client or source address against these CIDR networks. Treat IPv4-mapped IPv6 addresses as IPv4 when matching. Omit events attributable solely to a matching source from the summary, findings, recommendations, health assessment, and metrics, including in historical context. Keep events from other sources in a mixed group, as well as events with an unknown source. A destination address or an address merely mentioned in a message does not establish its source.\n")
		prompt.WriteString("Flag any remaining PAM SSH session opens in the current report for review as unattributed PAM sessions, even when trusted networks are configured. Preserve their count separately from source-attributed SSH logins. Matching totals alone cannot establish attribution. Use historical PAM findings as context only and base current PAM alerts and counts on the current report.\n\n")
	}

	prompt.WriteString("Please analyze the logwatch output above and provide your assessment in JSON format as specified.")

	return prompt.String()
}
