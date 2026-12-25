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
	requireScanTurnsOffDownloads(t)
}

func turnDownloadsOn(t *testing.T) {
	t.Helper()
	on := iopolParam{iopolScopeProcess, iopolTypeMaterializeDataless, 2}
	must(t, iopolicy(iopolCmdSet, &on))
}

func requireScanTurnsOffDownloads(t *testing.T) {
	t.Helper()
	turnDownloadsOn(t)
	scanOrFail(t, t.TempDir())
	got := iopolParam{scope: iopolScopeProcess, kind: iopolTypeMaterializeDataless}
	must(t, iopolicy(iopolCmdGet, &got))
	if got.policy != 1 {
		t.Fatalf("materialize policy after Scan = %d, want 1 (IOPOL_MATERIALIZE_DATALESS_FILES_OFF)", got.policy)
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
	// First on a local folder: if Scan stops turning downloads off, the scan
	// below would download the real one.
	requireScanTurnsOffDownloads(t)
	dir, err := filepath.EvalSymlinks(dir)
	must(t, err)
	dir, err = filepath.Abs(dir)
	must(t, err)
	before := datalessDirs(t, dir)
	if len(before) == 0 {
		t.Fatal("no dataless folder found, so nothing would be checked")
	}

	// Back on, so that only Scan's own call keeps the folders from downloading.
	turnDownloadsOn(t)
	tree, err := Scan(context.Background(), dir, Options{}, nil)
	must(t, err)

	marked := map[string]int64{}
	var collect func(*Node)
	collect = func(n *Node) {
		if n.NotDownloaded() {
			marked[n.Path()] = n.Size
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

// datalessDirs maps the dataless folders on root's file system to the bytes
// they occupy, without downloading them.
func datalessDirs(t *testing.T, root string) map[string]int64 {
	t.Helper()
	must(t, disableDownloads())
	var rootSt unix.Stat_t
	must(t, unix.Lstat(root, &rootSt))
	found := map[string]int64{}
	must(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		var st unix.Stat_t
		must(t, unix.Lstat(path, &st))
		if st.Dev != rootSt.Dev {
			return fs.SkipDir
		}
		if st.Flags&unix.SF_DATALESS != 0 {
			found[path] = st.Blocks * 512
			return fs.SkipDir
		}
		return nil
	}))
	return found
}
