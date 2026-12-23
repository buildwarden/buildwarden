//go:build !darwin && !windows

package hostroots

import (
	"os"
	"time"
)

func read(_ string, now time.Time) (*Roots, error) {
	return readBundles(os.Getenv, bundlePlaces, now)
}
