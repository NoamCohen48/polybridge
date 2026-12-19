package child

import (
	"os"
	"path/filepath"
	"testing"
)

// deadPID is a pid that is almost certainly not running.
const deadPID = "999999999"

func TestSweepRemovesOnlyStaleSocketDirs(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)

	stale := filepath.Join(tmp, dirPrefix+deadPID+"-abc")
	mustMkdir(t, stale)
	mustWrite(t, filepath.Join(stale, "s.sock"))

	foreign := filepath.Join(tmp, dirPrefix+deadPID+"-def")
	mustMkdir(t, foreign)
	mustWrite(t, filepath.Join(foreign, "important.txt"))

	oldName := filepath.Join(tmp, "pb-"+deadPID+"-mydata")
	mustMkdir(t, oldName)

	sweepStaleDirs()

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale socket dir still there: %v", err)
	}
	for _, keep := range []string{foreign, oldName} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s was removed: %v", keep, err)
		}
	}
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, p string) {
	t.Helper()
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}
