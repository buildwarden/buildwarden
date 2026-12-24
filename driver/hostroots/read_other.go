//go:build !darwin && !windows

package hostroots

import (
	"os"
	"time"
)

func read(_ string, _ Unchecked, now time.Time) (*Roots, error) {
	return readBundles(os.Getenv, bundlePlaces, now)
}
