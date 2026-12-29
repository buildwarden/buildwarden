package build

import (
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// [build.driver.container] is refused for a build of the three where their own
// table would be read, unless the input comes from that table or from above it.
func TestOldInputTable(t *testing.T) {
	const old = "[build.driver.container]\ndockerfile = \"df\"\n"
	for _, tc := range []struct {
		name, driver, conf string
		env                string // WARDEN_DOCKERFILE
		refused            bool
	}{
		{"alone", "podman", old, "", true},
		{"over a lower level", "docker", old + "[build]\ndockerfile = \"df\"\n", "", true},
		{"over the guest's level", "finch", old + "[build.guest.linux]\ndockerfile = \"df\"\n", "", true},
		{"under the driver's own", "podman", old + "[build.driver.podman]\ndockerfile = \"df\"\n", "",
			false},
		{"under the variable", "podman", old, "df", false},
		{"with a lower level alone", "podman", "[build]\ndockerfile = \"df\"\n", "", false},
		{"for a driver called container", "container", old, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := wardentest.InConfigFiles(t, tc.conf)
			wardentest.Write(t, dir, "df", "FROM alpine:3.21\n")
			cfg, err := config.Load(wardentest.ConfigFlag())
			if err != nil {
				t.Fatal(err)
			}
			b := &inputFor{cfg: cfg, driver: tc.driver,
				guest: config.StatedGuest("container:linux/amd64"), contextDir: dir}
			_, err = b.resolve(config.InputSettings{}, config.InputSettings{Dockerfile: tc.env})
			if !tc.refused {
				if err != nil {
					t.Error(err)
				}
				return
			}
			wardentest.WantFixable(t, err, "[build.driver.container] in "+wardentest.ConfigPath(t)+" is the input of "+
				"the old container driver, and this build uses "+tc.driver,
				"write it as [build.driver."+tc.driver+"], or as [build] for every driver")
		})
	}
}
