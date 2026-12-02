// Copyright (c) 2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package ocms

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/olegiv/logwatch-ai-go/internal/analyzer"
)

// TestReader_ReadFiles_RefusesAPlantedLink: a site's logs are read with their
// directory and owner, alone (log kind error) or with others (all), so a link
// the site user planted is refused rather than read as root.
func TestReader_ReadFiles_RefusesAPlantedLink(t *testing.T) {
	t.Parallel()

	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	site, unitDir := filepath.Join(base, "site"), filepath.Join(base, "unit")
	secret := filepath.Join(base, "secret")
	mainLog := filepath.Join(unitDir, "example", "ocms.log")
	errorLog := filepath.Join(site, "logs", "error.log")
	for path, content := range map[string]string{secret: "secret\n", mainLog: "2026-12-02 INFO served\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(errorLog), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, errorLog); err != nil {
		t.Fatal(err)
	}
	main := LogFile{Kind: "main", Path: mainLog, Within: unitDir, Owner: me.Username}
	planted := LogFile{Kind: "error", Path: errorLog, Within: site, Owner: me.Username}
	for name, files := range map[string][]LogFile{"error alone": {planted}, "all": {main, planted}} {
		got, err := NewReader(10, false, 100000).ReadFiles(files)
		if !errors.Is(err, analyzer.ErrUnsafeSource) || strings.Contains(got, "secret") {
			t.Errorf("%s: ReadFiles() = %q, %v; want it refused", name, got, err)
		}
	}
	if got, err := NewReader(10, false, 100000).ReadFiles([]LogFile{main}); err != nil || got != "2026-12-02 INFO served\n" {
		t.Errorf("main alone = %q, %v", got, err)
	}
}
