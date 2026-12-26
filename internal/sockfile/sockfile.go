// Package sockfile removes the leftover socket file of an earlier run.
package sockfile

import (
	"errors"
	"fmt"
	"os"
)

// RemoveStale deletes the file at path when it is a socket. It does nothing when
// the path is free, and it refuses to delete any other kind of file.
func RemoveStale(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("%s exists and is not a socket", path)
	}
	return os.Remove(path)
}
