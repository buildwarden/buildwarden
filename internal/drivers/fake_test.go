package drivers

import (
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// fakeSel is the fake, selected for a build of its first guest, of kind.
func fakeSel(t *testing.T, kind string) *Selected {
	t.Helper()
	sd, err := findNamed(&config.Config{}, Selection{Value: wardentest.UseFake(t, kind), Source: config.SourceFlag})
	if err != nil {
		t.Fatal(err)
	}
	sd.Guest = config.StatedGuest(sd.statement().guests[0])
	return sd
}
