package build

import (
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// The relay image is a container driver's to check: a build of a VM driver does not
// read the key.
func TestRelayImageNotCheckedUnderAVMDriver(t *testing.T) {
	wardentest.InConfigFiles(t, "[runtime]\nrelay_image = \"--volume=/:/host\"\n")
	wardentest.CaptureLog(t)
	cfg, err := config.Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatal(err)
	}
	_, err = unflagged().NewRequest(cfg, fakeSel(t, config.KindVM), buildProject(t))
	if err != nil && strings.Contains(err.Error(), "relay_image") {
		t.Errorf("a VM driver's build checked the relay image: %v", err)
	}
}
