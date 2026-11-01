//go:build !windows

package main

import (
	"errors"
	"syscall"
)

func lifecycleSupported() error { return nil }

// detachedSysProcAttr places the daemon in its own session so it survives the terminal.
func detachedSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func signalTerm(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }
func signalKill(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) }
