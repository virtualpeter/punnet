package homelock

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// With takes an exclusive lock on PUNNET_HOME for the duration of fn.
func With(home string, fn func() error) error {
	if home == "" {
		return fmt.Errorf("home directory is required")
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	path := filepath.Join(home, ".lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock %s: %w", path, err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}
