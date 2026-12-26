//go:build !windows

package main

// serviceRegistered reports false: a Windows service is registered on Windows
// alone.
func serviceRegistered(string) (bool, error) { return false, nil }
