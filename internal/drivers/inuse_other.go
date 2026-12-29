//go:build !windows

package drivers

// fileHeld reports whether another program holds the file at path so that it
// can be neither replaced nor removed, which only Windows does.
func fileHeld(string) bool { return false }

// renameBusy reports whether a rename failed for a file that is held a moment
// longer, which only Windows does.
func renameBusy(error) bool { return false }
