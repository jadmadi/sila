package assess

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type stubFileInfo struct {
	name string
	mode fs.FileMode
}

func (s stubFileInfo) Name() string       { return s.name }
func (s stubFileInfo) Size() int64        { return 0 }
func (s stubFileInfo) Mode() fs.FileMode  { return s.mode }
func (s stubFileInfo) ModTime() time.Time { return time.Time{} }
func (s stubFileInfo) IsDir() bool        { return s.mode.IsDir() }
func (s stubFileInfo) Sys() any           { return nil }

func TestInjectReadOnlyToolchainBindsSkipsSymlinkDestinations(t *testing.T) {
	// Use synthetic paths outside /tmp via the lstat seam so the test remains
	// hermetic even when executed inside a /tmp-rooted bwrap sandbox.
	realCache := "/opt/sila-test-toolchain/real-cache"
	linkCache := "/opt/sila-test-toolchain/link-cache"
	lstat := func(path string) (os.FileInfo, error) {
		switch filepath.Clean(path) {
		case realCache:
			return stubFileInfo{name: "real-cache", mode: fs.ModeDir | 0o755}, nil
		case linkCache:
			return stubFileInfo{name: "link-cache", mode: fs.ModeSymlink | 0o777}, nil
		default:
			return nil, os.ErrNotExist
		}
	}
	args := []string{"--unshare-net", "--", "sila"}

	got := injectReadOnlyToolchainBindsWithLstat(args, []string{
		"GOMODCACHE=" + linkCache,
		"PATH=" + filepath.Join(linkCache, "bin"),
	}, "", lstat)
	for _, a := range got {
		if strings.Contains(a, linkCache) {
			t.Fatalf("symlink destination %q must be skipped, args=%v", a, got)
		}
	}
	if len(got) != len(args) {
		t.Fatalf("symlink-only env must not add binds, got %v", got)
	}

	gotReal := injectReadOnlyToolchainBindsWithLstat(args, []string{"GOROOT=" + realCache}, "", lstat)
	want := []string{"--unshare-net", "--ro-bind-try", realCache, realCache, "--", "sila"}
	if !reflect.DeepEqual(gotReal, want) {
		t.Fatalf("real toolchain dir must bind before --: got %v want %v", gotReal, want)
	}

	// Verify /tmp paths are never re-bound even when lstat reports a real dir.
	tmpCache := "/tmp/sila-test-toolchain/real-cache"
	lstatWithTmp := func(path string) (os.FileInfo, error) {
		if filepath.Clean(path) == tmpCache {
			return stubFileInfo{name: "real-cache", mode: fs.ModeDir | 0o755}, nil
		}
		return lstat(path)
	}
	gotTmp := injectReadOnlyToolchainBindsWithLstat(args, []string{"GOROOT=" + tmpCache}, "", lstatWithTmp)
	if !reflect.DeepEqual(gotTmp, args) {
		t.Fatalf("/tmp toolchain dir must not be re-bound: got %v want %v", gotTmp, args)
	}
}

func TestInjectReadOnlyToolchainBindsWithoutSeparator(t *testing.T) {
	realCache := "/opt/sila-test-toolchain/real-cache"
	lstat := func(path string) (os.FileInfo, error) {
		if filepath.Clean(path) == realCache {
			return stubFileInfo{name: "real-cache", mode: fs.ModeDir | 0o755}, nil
		}
		return nil, os.ErrNotExist
	}
	args := []string{"--unshare-net"}
	got := injectReadOnlyToolchainBindsWithLstat(args, []string{"GOMODCACHE=" + realCache}, "", lstat)
	if !reflect.DeepEqual(got, args) {
		t.Fatalf("args without -- must be unchanged, got %v", got)
	}
}
