package musicfolder

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// statxCalls holds the statx system call numbers, which syscall does not have.
var statxCalls = map[string]uintptr{"arm": 397, "amd64": 332}

// statxData is struct statx of Linux, with only the used fields named.
type statxData struct {
	mask      uint32
	_         [76]byte
	birthSec  int64
	birthNsec uint32
	_         [164]byte
}

// birthTime returns when the file at path was created, or fallback when the
// system cannot tell.
func birthTime(path string, fallback time.Time) time.Time {
	const (
		noFollow  = 0x100
		wantBirth = 0x800
	)
	call, known := statxCalls[runtime.GOARCH]
	name, err := syscall.BytePtrFromString(path)
	if !known || err != nil {
		return fallback
	}
	currentDir := -100
	var data statxData
	_, _, errno := syscall.Syscall6(call, uintptr(currentDir), uintptr(unsafe.Pointer(name)),
		noFollow, wantBirth, uintptr(unsafe.Pointer(&data)), 0)
	if errno != 0 || data.mask&wantBirth == 0 {
		return fallback
	}
	return time.Unix(data.birthSec, int64(data.birthNsec))
}
