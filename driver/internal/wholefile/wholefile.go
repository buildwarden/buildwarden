// Package wholefile writes a file whole or not at all.
package wholefile

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Write writes the file path, with the permissions mode, from what fill
// writes. It goes through a temporary file beside path and a rename, so that
// no reader sees a part of it and a failure leaves what was there.
func Write(path string, mode fs.FileMode, fill func(io.Writer) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := fill(tmp); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
