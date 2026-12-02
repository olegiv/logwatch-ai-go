// Copyright (c) 2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package analyzer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestReadSourceFileWithGuards_Within: logwatch-ai runs as root and reads
// logs in directories a site user can write. With Within set, the read stays
// in that directory and takes only a regular file the user could not have
// swapped for something else: never a link (inside or out), a FIFO, or a
// file whose owner Owners does not list.
func TestReadSourceFileWithGuards_Within(t *testing.T) {
	t.Parallel()

	const logLine = "2026-12-02T10:00:00Z INFO request served\n"
	for name, c := range map[string]struct {
		plant  func(t *testing.T, site, outside string) // site: the Within directory
		within func(site string) string
		owners []int
		want   error // nil: the read succeeds with logLine
	}{
		"regular file": {},
		"link as the file, inside the tree": {plant: func(t *testing.T, site, _ string) {
			writeFile(t, filepath.Join(site, "data", "app.db"), "site data\n")
			replaceWithLink(t, filepath.Join("..", "data", "app.db"), filepath.Join(site, "logs", "error.log"))
		}, want: ErrUnsafeSource},
		"link as the file, out of the tree": {plant: func(t *testing.T, site, outside string) {
			replaceWithLink(t, filepath.Join(outside, "secret"), filepath.Join(site, "logs", "error.log"))
		}, want: ErrUnsafeSource},
		"directory link out of the tree": {plant: func(t *testing.T, site, outside string) {
			writeFile(t, filepath.Join(outside, "logs", "error.log"), "secret\n")
			if err := os.RemoveAll(filepath.Join(site, "logs")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(outside, "logs"), filepath.Join(site, "logs")); err != nil {
				t.Fatal(err)
			}
		}, want: ErrUnsafeSource},
		"FIFO as the file": {plant: func(t *testing.T, site, _ string) {
			path := filepath.Join(site, "logs", "error.log")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
		}, want: ErrUnsafeSource},
		"directory to read in is a link": {within: func(site string) string {
			link := site + "-link"
			if err := os.Symlink(site, link); err != nil {
				panic(err)
			}
			return link
		}, want: ErrUnsafeSource},
		"another owner": {owners: []int{os.Getuid() + 1}, want: ErrUnsafeSource},
		"missing file": {plant: func(t *testing.T, site, _ string) {
			if err := os.Remove(filepath.Join(site, "logs", "error.log")); err != nil {
				t.Fatal(err)
			}
		}, want: fs.ErrNotExist},
		"missing directory": {within: func(site string) string { return filepath.Join(site, "absent") }, want: fs.ErrNotExist},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			site, outside := filepath.Join(base, "site"), filepath.Join(base, "outside")
			writeFile(t, filepath.Join(site, "logs", "error.log"), logLine)
			writeFile(t, filepath.Join(outside, "secret"), "secret\n")
			if c.plant != nil {
				c.plant(t, site, outside)
			}
			within := site
			if c.within != nil {
				within = c.within(site)
			}
			owners := c.owners
			if owners == nil {
				owners = []int{0, os.Getuid()}
			}
			got, err := readWithTimeout(t, filepath.Join(within, "logs", "error.log"), FileReadOptions{
				SourceLabel: "site log", MaxSizeMB: 1, MaxAge: time.Hour, Within: within, Owners: owners,
			})
			if c.want == nil {
				if err != nil || got != logLine {
					t.Fatalf("read = %q, %v; want the log", got, err)
				}
				return
			}
			if !errors.Is(err, c.want) || strings.Contains(got, "secret") || strings.Contains(got, "site data") {
				t.Fatalf("read = %q, %v; want %v", got, err, c.want)
			}
			if errors.Is(c.want, fs.ErrNotExist) && errors.Is(err, ErrUnsafeSource) {
				t.Fatalf("a missing file was reported unsafe: %v", err)
			}
		})
	}
}

// TestReadSourceFileWithGuards_OutsideWithin: a path outside Within is
// refused before anything is opened.
func TestReadSourceFileWithGuards_OutsideWithin(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	writeFile(t, filepath.Join(base, "other", "error.log"), "secret\n")
	_, err := ReadSourceFileWithGuards(filepath.Join(base, "other", "error.log"), FileReadOptions{
		SourceLabel: "site log", MaxSizeMB: 1, Within: filepath.Join(base, "site"),
	}, func(string) error { return nil })
	if !errors.Is(err, ErrUnsafeSource) {
		t.Fatalf("read outside Within: %v", err)
	}
}

// TestReadSourceFileWithGuards_OperatorPathFollowsLinks: without Within, an
// operator's own path keeps working when it is a symlink.
func TestReadSourceFileWithGuards_OperatorPathFollowsLinks(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	writeFile(t, filepath.Join(base, "real.log"), "operator log\n")
	if err := os.Symlink(filepath.Join(base, "real.log"), filepath.Join(base, "link.log")); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSourceFileWithGuards(filepath.Join(base, "link.log"), FileReadOptions{
		SourceLabel: "logwatch", MaxSizeMB: 1,
	}, func(string) error { return nil })
	if err != nil || got != "operator log\n" {
		t.Fatalf("operator path: %q, %v", got, err)
	}
}

// readWithTimeout reads path as ReadSourceFileWithGuards would and fails
// the test if the read blocks, as an open of a FIFO would.
func readWithTimeout(t *testing.T, path string, opts FileReadOptions) (string, error) {
	t.Helper()
	type result struct {
		content string
		err     error
	}
	done := make(chan result, 1)
	go func() {
		content, err := ReadSourceFileWithGuards(path, opts, func(string) error { return nil })
		done <- result{content, err}
	}()
	select {
	case r := <-done:
		return r.content, r.err
	case <-time.After(10 * time.Second):
		t.Fatal("the read blocked")
		return "", nil
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
}

func replaceWithLink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}
