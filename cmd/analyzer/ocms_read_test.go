// Copyright (c) 2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/olegiv/logwatch-ai-go/internal/analyzer"
	"github.com/olegiv/logwatch-ai-go/internal/config"
	"github.com/olegiv/logwatch-ai-go/internal/ocms"
)

// TestRegistryOCMSPathsReachTheGuardedRead: every path derived from the
// OCMS registry, also a single one (log kind error), goes to the reader with
// its directory and owner, so a link a site user planted is refused rather
// than read as root.
func TestRegistryOCMSPathsReachTheGuardedRead(t *testing.T) {
	t.Parallel()

	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	site := config.OCMSSite{ID: "example", InstanceDir: filepath.Join(base, "site"), SystemUser: me.Username, UnitLogDir: filepath.Join(base, "unit")}
	paths, err := site.LogPaths(config.OCMSLogKindError, config.OCMSLogRangeToday)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{LogSourceType: "ocms", OCMSLogPaths: paths}
	if !readsOCMSFiles(cfg) {
		t.Fatal("a single registry path bypasses the guarded read")
	}
	files := ocmsLogFiles(cfg.GetOCMSLogPaths())
	if len(files) != 1 || files[0].Within != site.InstanceDir || files[0].Owner != me.Username {
		t.Fatalf("guards lost on the way to the reader: %+v", files)
	}

	secret := filepath.Join(base, "secret")
	if err := os.WriteFile(secret, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(site.InstanceDir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(site.InstanceDir, "logs", "error.log")); err != nil {
		t.Fatal(err)
	}
	got, err := ocms.NewReader(10, false, 100000).ReadFiles(files)
	if !errors.Is(err, analyzer.ErrUnsafeSource) || strings.Contains(got, "secret") {
		t.Fatalf("planted error log: %q, %v", got, err)
	}
}
