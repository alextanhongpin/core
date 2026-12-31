//go:build unix

package cache_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alextanhongpin/core/dsync/cache"
)

// Regression: the directory and files were readable by every local user.
func TestFSPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	fs, err := cache.NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer fs.Close()
	if err := fs.Store(t.Context(), "key", []byte("secret"), 0); err != nil {
		t.Fatal(err)
	}
	if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("%s has mode %o", path, perm)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
