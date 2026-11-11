//go:build darwin

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func m2KernelProcessIdentity(pid int) (m2GatewayProcessIdentity, error) {
	if pid <= 1 {
		return m2GatewayProcessIdentity{}, errors.New("invalid process PID")
	}
	infos, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if err != nil {
		return m2GatewayProcessIdentity{}, err
	}
	if len(infos) == 0 {
		return m2GatewayProcessIdentity{}, unix.ESRCH
	}
	if len(infos) != 1 {
		return m2GatewayProcessIdentity{}, errors.New("ambiguous kinfo_proc slice")
	}
	info := infos[0]
	if info.Proc.P_pid != int32(pid) || info.Proc.P_stat == 5 {
		return m2GatewayProcessIdentity{}, unix.ESRCH
	}
	if info.Eproc.Ucred.Uid != uint32(os.Getuid()) {
		return m2GatewayProcessIdentity{}, errors.New("foreign process UID")
	}
	return m2GatewayProcessIdentity{
		PID:          pid,
		Seconds:      info.Proc.P_starttime.Sec,
		Microseconds: info.Proc.P_starttime.Usec,
	}, nil
}
