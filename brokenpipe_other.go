//go:build !windows

package main

import "syscall"

// brokenPipeErrs: on Unix a write to a closed stdout pipe normally ends the
// process with SIGPIPE first; EPIPE covers the rest (e.g. SIGPIPE ignored).
var brokenPipeErrs = []error{syscall.EPIPE}
