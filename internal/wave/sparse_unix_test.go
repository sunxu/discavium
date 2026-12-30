//go:build !windows

package wave

import "os"

func markSparse(_ *os.File) error { return nil }
