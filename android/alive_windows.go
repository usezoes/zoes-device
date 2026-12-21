package android

import (
	"strconv"
	"syscall"
)

const (
	processQueryLimited = 0x1000
	stillActive         = 259
)

// alive says whether the process with this id runs.
func alive(pid string) bool {
	n, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || n == 0 {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimited, false, uint32(n))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == stillActive
}
