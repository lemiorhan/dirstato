package scan

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestScanTurnsOffCloudDownloads(t *testing.T) {
	on := iopolParam{iopolScopeProcess, iopolTypeMaterializeDataless, 2}
	must(t, iopolicy(iopolCmdSet, &on))
	scanOrFail(t, t.TempDir())
	got := iopolParam{scope: iopolScopeProcess, kind: iopolTypeMaterializeDataless}
	must(t, iopolicy(iopolCmdGet, &got))
	if got.policy != 1 {
		t.Errorf("materialize policy after Scan = %d, want 1 (IOPOL_MATERIALIZE_DATALESS_FILES_OFF)", got.policy)
	}
}

func TestListFailure(t *testing.T) {
	for _, tc := range []struct {
		errno         unix.Errno
		notDownloaded bool
	}{
		{unix.EDEADLK, true},
		{unix.EACCES, false},
		{unix.EIO, false},
	} {
		n := &Node{flags: flagDir | listFailure(&os.PathError{Op: "open", Path: "x", Err: tc.errno})}
		if n.NotDownloaded() != tc.notDownloaded || n.Unreadable() == tc.notDownloaded {
			t.Errorf("%v: NotDownloaded = %v, Unreadable = %v; want %v and %v",
				tc.errno, n.NotDownloaded(), n.Unreadable(), tc.notDownloaded, !tc.notDownloaded)
		}
	}
}

// TestEvalCloudDir needs a real cloud folder, because only a file provider can
// create a dataless folder:
// DIRSTATO_CLOUD_DIR=~/Library/"Mobile Documents" go test -run CloudDir -v ./internal/scan
// It does not compare with du, which may download the folders itself.
func TestEvalCloudDir(t *testing.T) {
	dir := os.Getenv("DIRSTATO_CLOUD_DIR")
	if dir == "" {
		t.Skip("DIRSTATO_CLOUD_DIR not set")
	}
	dir, err := filepath.Abs(dir)
	must(t, err)
	before := datalessDirs(t, dir)
	if len(before) == 0 {
		t.Fatal("no dataless folder found, so nothing would be checked")
	}

	// Back on, so that only Scan's own call keeps the folders from downloading.
	on := iopolParam{iopolScopeProcess, iopolTypeMaterializeDataless, 2}
	must(t, iopolicy(iopolCmdSet, &on))
	tree, err := Scan(context.Background(), dir, Options{}, nil)
	must(t, err)

	marked := map[string]bool{}
	var collect func(*Node)
	collect = func(n *Node) {
		if n.NotDownloaded() {
			marked[n.Path()] = true
			if n.Unreadable() {
				t.Errorf("%s: dataless folder is marked unreadable", n.Path())
			}
		}
		for _, c := range n.Children {
			collect(c)
		}
	}
	collect(tree.Root)
	if !maps.Equal(marked, before) {
		t.Errorf("marked not downloaded: %v\ndataless before the scan: %v", marked, before)
	}
	if after := datalessDirs(t, dir); !maps.Equal(after, before) {
		t.Errorf("dataless after the scan: %v\nbefore: %v", after, before)
	}
	t.Logf("dataless=%d files=%d errors=%d", len(before), tree.Root.Files, tree.Errors())
}

// datalessDirs lists the dataless folders under root without downloading them.
func datalessDirs(t *testing.T, root string) map[string]bool {
	t.Helper()
	must(t, disableDownloads())
	found := map[string]bool{}
	must(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		var st unix.Stat_t
		must(t, unix.Lstat(path, &st))
		if st.Flags&unix.SF_DATALESS != 0 {
			found[path] = true
			return fs.SkipDir
		}
		return nil
	}))
	return found
}
