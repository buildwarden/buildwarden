package config

import (
	"errors"
	"fmt"
	"io"

	"github.com/BurntSushi/toml"

	"github.com/buildwarden/buildwarden/driver"
)

// trailingKey is the setting as every message names it.
const trailingKey = "[relay] trailing_download_timeout_seconds"

// trailingDownloadTimeout reads [relay] trailing_download_timeout_seconds
// from the file's bytes, apart from Config's typed fields, so that a value of
// the wrong type gets the key's own message. It is refused as the file loads
// (UX-08), and no value is used in its place (GLOBAL-10).
func trailingDownloadTimeout(path string, data []byte) (int64, error) {
	var f struct {
		Relay struct {
			Trailing any `toml:"trailing_download_timeout_seconds"`
		} `toml:"relay"`
	}
	if _, err := toml.Decode(string(data), &f); err != nil {
		return 0, nil // the typed decode reports the syntax
	}
	const fix = "set it to 0 (no wait, the default), a number of seconds such as 30, " +
		"or -1 to wait until every download has ended"
	shown := driver.EscapeOutside(path)
	switch v := f.Relay.Trailing.(type) {
	case nil:
		return 0, nil
	case int64:
		if v < -1 {
			return 0, driver.Fixable(fix, "%s in %s: %d is not 0, -1 or a positive "+
				"number of seconds", trailingKey, shown, v)
		}
		return v, nil
	case string:
		return 0, driver.Fixable(fix, "%s in %s: %q is not a whole number of seconds",
			trailingKey, shown, v)
	default:
		return 0, driver.Fixable(fix, "%s in %s: %v is not a whole number of seconds",
			trailingKey, shown, v)
	}
}

// PrintTrailing prints the line that says how long a build's relay waits at
// its completion; with no wait it prints nothing.
func PrintTrailing(cfg *Config, print func(string)) {
	seconds := cfg.Relay.TrailingDownloadTimeout
	source := fmt.Sprintf("(%s in %s)", trailingKey, cfg.Relay.TrailingSource)
	switch {
	case seconds > 0:
		print(fmt.Sprintf("At completion the relay waits up to %ds for downloads in "+
			"progress %s", seconds, source))
	case seconds < 0:
		print("At completion the relay waits for every download in progress to end, " +
			"bounded only by --timeout " + source)
	}
}

// DoctorTrailing is PrintTrailing in doctor's report, without the prefix.
func DoctorTrailing(out io.Writer, cfg *Config) {
	PrintTrailing(cfg, func(line string) { fmt.Fprintln(out, line) })
}

// TrailingRefused words the claim error of a relay that does not know
// trailing_download_timeout_seconds; any other error is returned as it is.
func TrailingRefused(err error, source string) error {
	var refused *driver.TrailingDownloadTimeoutError
	if !errors.As(err, &refused) {
		return err
	}
	return driver.Fixable(
		fmt.Sprintf("remove %s from %s, or set it to 0, for builds with this driver",
			trailingKey, source),
		"this driver's relay does not take %s (%v)", trailingKey, refused.Reply)
}
