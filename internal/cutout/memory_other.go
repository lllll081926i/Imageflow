//go:build !windows && !linux

package cutout

func availableMemory() (uint64, bool) { return 0, false }
