// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package logwatch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/olegiv/logwatch-ai-go/internal/analyzer"
)

func TestPAMGeneratorUmask(t *testing.T) {
	// Load only the two publisher functions. Never run Logwatch, syslog or
	// the rest of the cron script. Simulate root only in this test copy.
	script, err := os.ReadFile("../../scripts/generate-logwatch.sh")
	if err != nil {
		t.Fatal(err)
	}
	var functions strings.Builder
	for _, name := range []string{"publish_file", "publish_pam_evidence"} {
		start := name + "() {"
		_, rest, found := strings.Cut(string(script), start)
		body, _, closed := strings.Cut(rest, "\n}")
		if !found || !closed {
			t.Fatalf("missing generator function %s", name)
		}
		functions.WriteString(start + strings.ReplaceAll(body, "$EUID", "0") + "\n}\n")
	}

	// Supply a fixed day on both BSD and GNU systems. The real publishers
	// create, hash and rename the files under the inherited mask.
	day, ok := logwatchReportDay(dailyPAMReport, time.UTC)
	if !ok {
		t.Fatal("invalid report fixture")
	}
	const run = `
set -euo pipefail
WORK_DIR=$PWD
OUTPUT_PATH=$PWD/published
RANGE=yesterday
fixture_start=$2
fixture_end=$3
date() { if [[ $2 == *"1 day" ]]; then echo "$fixture_end"; else echo "$fixture_start"; fi; }
if ! command -v sha256sum >/dev/null; then
    sha256sum() { shasum -a 256 "$@"; }
fi
umask "$1"
case "$4" in
    broad)
        # A pre-existing staged file retains its mode across redirection.
        : > "$WORK_DIR/pam-evidence"
        chmod 0644 "$WORK_DIR/pam-evidence"
        ;;
    failure)
        chmod() { return 1; }
        if publish_pam_evidence; then exit 1; fi
        [[ "$PAM_STATE" == staging_failed && ! -e "$OUTPUT_PATH.pam-evidence" ]]
        [[ $(umask) == "$1" ]]
        exit 0
        ;;
esac
publish_pam_evidence
[[ $(umask) == "$1" ]]
publish_file "$WORK_DIR/report" "$OUTPUT_PATH"
`
	for _, tc := range []struct{ name, mask string }{
		{"0022", "0022"},
		{"0027", "0027"},
		{"0077", "0077"},
		{"0000", "0000"},
		{"broad", "0022"},
		{"failure", "0022"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			const input = "Dec 20 09:28:22 leon sshd[42]: pam_unix(sshd:session): session opened for user root(uid=0) by root(uid=0)\n"
			for name, data := range map[string]string{"report": dailyPAMReport, "pam-input": input} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), "/bin/bash", "-c", functions.String()+run,
				"fixture", tc.mask, fmt.Sprint(day.start.Unix()), fmt.Sprint(day.end.Unix()), tc.name)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=/usr/bin:/bin", "TZ=UTC"}
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("publish: %v: %s", err, output)
			}
			if tc.name == "failure" {
				return
			}
			path := filepath.Join(dir, "published.pam-evidence")
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode() != 0o600 {
				t.Fatalf("published evidence mode %04o, want 0600", info.Mode())
			}
			capture, err := analyzer.ReadSourceFileWithGuards(path, analyzer.FileReadOptions{
				Within: dir, Owners: []int{os.Getuid()}, OwnerOnly: true, MaxSizeMB: 16,
			}, func(string) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			report, err := os.ReadFile(filepath.Join(dir, "published"))
			if err != nil {
				t.Fatal(err)
			}
			if _, rows, ok := parsePAMCapture(string(report), capture); !ok || len(rows) != 1 {
				t.Fatal("published evidence did not bind to the report")
			}
		})
	}
}
