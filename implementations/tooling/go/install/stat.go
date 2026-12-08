package install

import "golang.org/x/sys/unix"

// syncAll flushes the whole system's dirty data. On Linux, sync(2) waits for
// completion. The call ignores the result that some systems return.
func syncAll() { unix.Sync() }

// modeBits returns the file type and permission bits of a stat result. The
// field is narrower than 32 bits on some systems.
func modeBits(state *unix.Stat_t) uint32 { return widen(state.Mode) }

func widen[T ~uint16 | ~uint32](value T) uint32 { return uint32(value) }
