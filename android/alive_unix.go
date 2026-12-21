//go:build !windows

package android

import (
	"errors"
	"strconv"
	"syscall"
)

// alive says whether the process with this id runs.
func alive(pid string) bool {
	n, err := strconv.Atoi(pid)
	if err != nil || n <= 0 {
		return false
	}
	err = syscall.Kill(n, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
