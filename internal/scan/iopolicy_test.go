package scan

import (
	"context"
	"os"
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
	tree, err := Scan(context.Background(), dir, Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dataless := 0
	var check func(*Node)
	check = func(n *Node) {
		if n.IsDir() {
			var st unix.Stat_t
			must(t, unix.Lstat(n.Path(), &st))
			want := st.Flags&unix.SF_DATALESS != 0
			if want {
				dataless++
			}
			if n.NotDownloaded() != want {
				t.Errorf("%s: NotDownloaded = %v, dataless on disk = %v", n.Path(), n.NotDownloaded(), want)
			}
			if want && n.Unreadable() {
				t.Errorf("%s: dataless folder is marked unreadable", n.Path())
			}
		}
		for _, c := range n.Children {
			check(c)
		}
	}
	check(tree.Root)
	if dataless == 0 {
		t.Fatal("no dataless folder found, so nothing was checked")
	}
	t.Logf("dataless=%d files=%d errors=%d", dataless, tree.Root.Files, tree.Errors())
}
