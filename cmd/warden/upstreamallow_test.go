package main

import (
	"bytes"
	"testing"
)

// The link in effect, the flag's here, is checked before anything is made, by
// a build and by doctor alike.
func TestUpstreamAllowInsideTheLink(t *testing.T) {
	defer func() { flagBuild.buildLink = "" }()
	proj := inConfigFiles(t, upstreamAllowFile(`"10.9.0.1"`))
	cfg, err := LoadConfig(configFlag())
	if err != nil {
		t.Fatal(err)
	}
	flagBuild.buildLink = "10.9.0.0/30"
	stderr := captureLog(t)
	_, err = flagBuild.newRequest(cfg, fakeSel(t, kindVM), scriptIn(proj))
	const reason = "is inside the build link 10.9.0.0/30"
	wantUpstreamAllowError(t, err, "warden.toml", "10.9.0.1", reason)
	if stderr.Len() != 0 {
		t.Errorf("printed %q", stderr)
	}

	flagDriver = useFake(t, kindVM)
	var out bytes.Buffer
	doctorCmd.SetOut(&out)
	defer doctorCmd.SetOut(nil)
	wantUpstreamAllowError(t, doctorCmd.RunE(doctorCmd, nil), "warden.toml", "10.9.0.1",
		reason)
}
