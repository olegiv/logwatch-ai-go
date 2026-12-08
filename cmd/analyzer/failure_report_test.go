// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type fakeFailureNotifier struct {
	calls         int
	logSourceType string
	siteName      string
	runErr        error
	sendErr       error
}

func (f *fakeFailureNotifier) SendFailureReport(logSourceType, siteName string, runErr error) error {
	f.calls++
	f.logSourceType = logSourceType
	f.siteName = siteName
	f.runErr = runErr
	return f.sendErr
}

func TestReportRunFailure(t *testing.T) {
	readErr := errors.New("failed to read log content: no readable OCMS log files (all missing)")

	tests := []struct {
		name      string
		runErr    error
		sendErr   error
		wantCalls int
	}{
		{name: "error is reported once", runErr: readErr, wantCalls: 1},
		{name: "success is not reported", runErr: nil, wantCalls: 0},
		{name: "cancelled run is not reported", runErr: context.Canceled, wantCalls: 0},
		{
			name:      "wrapped cancellation is not reported",
			runErr:    fmt.Errorf("LLM analysis failed: %w", context.Canceled),
			wantCalls: 0,
		},
		{
			name:      "failed send is tolerated",
			runErr:    readErr,
			sendErr:   errors.New("telegram unavailable"),
			wantCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notifier := &fakeFailureNotifier{sendErr: tt.sendErr}

			reportRunFailure(notifier, "ocms", "Example Site", tt.runErr, nil)

			if notifier.calls != tt.wantCalls {
				t.Fatalf("SendFailureReport calls = %d, want %d", notifier.calls, tt.wantCalls)
			}
			if tt.wantCalls == 0 {
				return
			}
			if notifier.logSourceType != "ocms" || notifier.siteName != "Example Site" {
				t.Errorf("reported source/site = %q/%q, want ocms/Example Site",
					notifier.logSourceType, notifier.siteName)
			}
			if !errors.Is(notifier.runErr, tt.runErr) {
				t.Errorf("reported error = %v, want %v", notifier.runErr, tt.runErr)
			}
		})
	}
}
