package drivers

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// fileHeld reports whether another program holds the file at path so that it
// can be neither replaced nor removed, as Windows holds the file of a running
// program. A program that has just ended can hold its file a moment longer.
func fileHeld(path string) bool {
	for wait := 0; ; wait++ {
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err == nil {
			f.Close()
			return false
		}
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return false
		}
		if wait == 20 {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// renameBusy reports whether a rename failed for a file that is held a moment
// longer. A program that runs or has just ended denies access to its file, and a
// scanner that reads one shares it with nobody.
func renameBusy(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
