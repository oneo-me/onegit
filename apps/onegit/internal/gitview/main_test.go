package gitview

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestMain keeps Git from rewriting line endings, so the tests compare the
// same bytes whatever the machine's Git configuration says.
func TestMain(m *testing.M) {
	nsgotest.MainFunc(func() int {
		os.Setenv("GIT_CONFIG_COUNT", "1")
		os.Setenv("GIT_CONFIG_KEY_0", "core.autocrlf")
		os.Setenv("GIT_CONFIG_VALUE_0", "false")
		return m.Run()
	})
}

// chmodWritable clears read-only attributes inside dir so Windows TempDir
// cleanup can remove read-only .git/objects files created by Git.
func chmodWritable(dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(p, 0o700)
		} else {
			_ = os.Chmod(p, 0o600)
		}
		return nil
	})
}

// tempDir returns a temporary directory whose contents are made writable
// before t.TempDir removes it on Windows.
func tempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(func() { chmodWritable(dir) })
	return dir
}
