//go:build windows

package main

import (
	"errors"
	"syscall"
)

var errLifecycleUnsupported = errors.New("start/stop/restart/status are not supported on Windows; use 'grove run' or a service manager")

func lifecycleSupported() error { return errLifecycleUnsupported }

func detachedSysProcAttr() *syscall.SysProcAttr { return nil }

func processAlive(pid int) bool { return false }

func signalTerm(pid int) error { return errLifecycleUnsupported }
func signalKill(pid int) error { return errLifecycleUnsupported }
