package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

func TestTrailingDownloadTimeoutFromTheFile(t *testing.T) {
	const fix = "set it to 0 (no wait, the default), a number of seconds such as 30, " +
		"or -1 to wait until every download has ended"
	for _, tt := range []struct {
		value, reason string // no reason is a value that is taken
		want          int64
	}{
		{value: "0"},
		{value: "30", want: 30},
		{value: "-1", want: -1},
		{value: "9223372036854775807", want: 9223372036854775807},
		{value: "-5", reason: "-5 is not 0, -1 or a positive number of seconds"},
		{value: `"30s"`, reason: `"30s" is not a whole number of seconds`},
		{value: "1.5", reason: "1.5 is not a whole number of seconds"},
		{value: "true", reason: "true is not a whole number of seconds"},
	} {
		t.Run(tt.value, func(t *testing.T) {
			wardentest.InConfigFiles(t, wardentest.TrailingFile(tt.value))
			cfg, err := Load(wardentest.ConfigFlag())
			if tt.reason == "" {
				if err != nil || cfg.Relay.TrailingDownloadTimeout != tt.want {
					t.Fatalf("got %+v, %v; want %d", cfg, err, tt.want)
				}
				return
			}
			var fe *driver.FixableError
			if !errors.As(err, &fe) || fe.Fix != fix ||
				!strings.HasPrefix(fe.Msg, "[relay] trailing_download_timeout_seconds in ") ||
				!strings.HasSuffix(fe.Msg, "warden.toml: "+tt.reason) {
				t.Errorf("err = %#v", err)
			}
		})
	}
}
