//go:build !windows

package main

// fileHeld reports whether another program holds the file at path so that it
// can be neither replaced nor removed, which only Windows does.
func fileHeld(string) bool { return false }
