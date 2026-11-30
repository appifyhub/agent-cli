//go:build unix

package cli

import "golang.org/x/sys/unix"

// opening a path swapped for a FIFO after stat must not block.
const notifyOpenFlags = unix.O_NONBLOCK
