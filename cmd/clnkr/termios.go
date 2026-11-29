//go:build darwin || (linux && !ppc64 && !ppc64le)

package main

import "syscall"

type terminalAttributes = syscall.Termios
