package main

import (
	"strings"
	"testing"
)

// The relay image is a container driver's to check: a build of a VM driver does not
// read the key.
func TestRelayImageNotCheckedUnderAVMDriver(t *testing.T) {
	inConfigFiles(t, "[runtime]\nrelay_image = \"--volume=/:/host\"\n")
	captureLog(t)
	cfg, err := LoadConfig(configFlag())
	if err != nil {
		t.Fatal(err)
	}
	_, err = unflagged().newRequest(cfg, fakeSel(t, kindVM), buildProject(t))
	if err != nil && strings.Contains(err.Error(), "relay_image") {
		t.Errorf("a VM driver's build checked the relay image: %v", err)
	}
}
