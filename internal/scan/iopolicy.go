package scan

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Values from <sys/resource.h>; the command numbers and the parameter struct
// are the ones libc's setiopolicy_np passes to the kernel.
const (
	iopolCmdGet = 1
	iopolCmdSet = 2

	iopolScopeProcess            = 0
	iopolTypeMaterializeDataless = 3
	iopolMaterializeDatalessOff  = 1
)

type iopolParam struct {
	scope, kind, policy int32
}

func iopolicy(cmd uintptr, param *iopolParam) error {
	if _, _, errno := unix.Syscall(unix.SYS_IOPOLICYSYS, cmd, uintptr(unsafe.Pointer(param)), 0); errno != 0 {
		return errno
	}
	return nil
}

// disableDownloads makes the kernel answer EDEADLK for a cloud folder whose
// contents are not on this disk. By default, listing such a folder downloads
// it and blocks for as long as the provider takes.
func disableDownloads() error {
	param := iopolParam{iopolScopeProcess, iopolTypeMaterializeDataless, iopolMaterializeDatalessOff}
	if err := iopolicy(iopolCmdSet, &param); err != nil {
		return fmt.Errorf("cannot turn off cloud downloads: %w", err)
	}
	return nil
}
