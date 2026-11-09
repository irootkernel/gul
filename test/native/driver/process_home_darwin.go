package main

import "golang.org/x/sys/unix"

func nativeProcessArguments(pid int) ([]byte, error) {
	return unix.SysctlRaw("kern.procargs2", pid)
}
