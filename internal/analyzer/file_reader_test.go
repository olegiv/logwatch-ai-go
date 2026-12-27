// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package analyzer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadSourceFileWithGuards_OwnerOnly(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "report.pam-evidence")
	if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := FileReadOptions{Within: dir, Owners: []int{os.Getuid()}, OwnerOnly: true, MaxSizeMB: 1}
	for _, mode := range []os.FileMode{0o644, 0o640, 0o666, 0o600} {
		t.Run(fmt.Sprintf("%04o", mode), func(t *testing.T) {
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			got, err := ReadSourceFileWithGuards(path, opts, func(string) error { return nil })
			if mode == 0o600 {
				if err != nil || got != "fixture" {
					t.Fatalf("owner-only input should be readable: %v", err)
				}
			} else if !errors.Is(err, ErrUnsafeSource) || got != "" {
				t.Fatalf("expected refusal without content, got %q, %v", got, err)
			}
		})
	}
}

func TestReadSourceFileWithGuards_Success(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	f := filepath.Join(tmpDir, "sample.log")
	content := strings.Repeat("line with enough content\n", 8)
	if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}

	got, err := ReadSourceFileWithGuards(f, FileReadOptions{
		SourceLabel: "sample",
		MaxSizeMB:   10,
		MaxAge:      24 * time.Hour,
	}, func(c string) error {
		if len(c) < 100 {
			t.Fatalf("expected content length >= 100, got %d", len(c))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ReadSourceFileWithGuards() error = %v", err)
	}
	if got != content {
		t.Fatalf("content mismatch")
	}
}

func TestReadSourceFileWithGuards_NotFound(t *testing.T) {
	t.Parallel()

	_, err := ReadSourceFileWithGuards("/tmp/no-such-file.log", FileReadOptions{
		SourceLabel: "sample",
		MaxSizeMB:   10,
		MaxAge:      24 * time.Hour,
	}, func(string) error { return nil })

	if err == nil || !strings.Contains(err.Error(), "sample file not found") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReadSourceFileWithGuards_TooOld(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	f := filepath.Join(tmpDir, "sample.log")
	content := strings.Repeat("line with enough content\n", 8)
	if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(f, old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	_, err := ReadSourceFileWithGuards(f, FileReadOptions{
		SourceLabel: "sample",
		MaxSizeMB:   10,
		MaxAge:      24 * time.Hour,
	}, func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "too old") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReadSourceFileWithGuards_NilValidator(t *testing.T) {
	t.Parallel()

	_, err := ReadSourceFileWithGuards(
		"/tmp/nonexistent.log",
		FileReadOptions{SourceLabel: "sample", MaxSizeMB: 1, MaxAge: 1 * time.Hour},
		nil,
	)
	if err == nil || !strings.Contains(err.Error(), "content validator is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}
