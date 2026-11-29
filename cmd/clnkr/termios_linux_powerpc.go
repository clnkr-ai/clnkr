//go:build linux && (ppc64 || ppc64le)

package main

// Linux PowerPC TCGETS and TCSETS use struct termios from asm/termbits.h.
// The kernel puts Cc before Line. Go's syscall.Termios uses the libc layout.
type terminalAttributes struct {
	Iflag, Oflag, Cflag, Lflag uint32
	Cc                         [19]uint8
	Line                       uint8
	Ispeed, Ospeed             uint32
}
