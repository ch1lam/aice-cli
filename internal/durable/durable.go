// Package durable owns flushing written files to stable storage.
package durable

import (
	"os"
	"testing"
)

// Sync flushes file to stable storage before a caller reports it saved.
//
// Test binaries skip the flush: it only matters across power loss, which no
// test can observe, and on macOS each one waits milliseconds for the disk.
func Sync(file *os.File) error {
	if testing.Testing() {
		return nil
	}
	return file.Sync()
}
