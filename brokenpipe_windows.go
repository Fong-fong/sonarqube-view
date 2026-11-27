package main

import "syscall"

// brokenPipeErrs are the errors a write to a pipe whose reader has gone
// returns on Windows. Which one depends on timing: ERROR_NO_DATA (232, "The
// pipe is being closed") while the reader is closing, ERROR_BROKEN_PIPE (109,
// "The pipe has been ended") once it has exited. Neither matches syscall.EPIPE.
var brokenPipeErrs = []error{syscall.Errno(232), syscall.ERROR_BROKEN_PIPE}
