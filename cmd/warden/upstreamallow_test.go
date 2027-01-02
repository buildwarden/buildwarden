package main

import (
	"bytes"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// The link in effect, the flag's here, is checked before anything is made, by
// a build and by doctor alike.
func TestUpstreamAllowInsideTheLink(t *testing.T) {
	defer func() { flagBuild.BuildLink = "" }()
	wardentest.InConfigFiles(t, wardentest.UpstreamAllowFile(`"10.9.0.1"`))
	cfg, err := config.Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatal(err)
	}
	flagBuild.BuildLink = "10.9.0.0/30"
	stderr := wardentest.CaptureLog(t)
	_, err = requestFor(t, cfg, config.KindVM)
	const reason = "is inside the build link 10.9.0.0/30"
	wardentest.WantUpstreamAllowError(t, err, "warden.toml", "10.9.0.1", reason)
	if stderr.Len() != 0 {
		t.Errorf("printed %q", stderr)
	}

	flagDriver = wardentest.UseFake(t, config.KindVM)
	var out bytes.Buffer
	doctorCmd.SetOut(&out)
	defer doctorCmd.SetOut(nil)
	wardentest.WantUpstreamAllowError(t, doctorCmd.RunE(doctorCmd, nil), "warden.toml", "10.9.0.1",
		reason)
}
