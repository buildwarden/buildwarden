package drivers

import (
	"runtime"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
)

// DRV-87: a describe whose images the schema passes and the contract does not
// is refused.
func TestDescribedImagesRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		images []Image
		noCmd  bool
		want   string
	}{
		"a good list": {images: []Image{{Name: "a:1", OS: "linux"},
			{Name: "b", OS: "linux", Default: true},
			{Name: "c", OS: "windows", Default: true}}},
		"no image-prepare": {images: cloudImages, noCmd: true,
			want: "image-prepare is not listed"},
		"another system": {images: []Image{{Name: "a", OS: "macos"}},
			want: `a is for "macos", which is not in image_os`},
		"a name twice": {images: []Image{{Name: "a", OS: "linux"},
			{Name: "a", OS: "windows"}}, want: "a is given twice"},
		"two defaults": {images: []Image{{Name: "a", OS: "linux", Default: true},
			{Name: "b", OS: "linux", Default: true}},
			want: "b is a second default for linux"},
	} {
		d := listing("x", FoundOnPath, "linux", []string{"linux", "windows"},
			tc.images...).Bin.Desc
		if tc.noCmd {
			d.Commands = []string{"run", "reap"}
		}
		err := d.checkImages()
		if tc.want == "" && err != nil || tc.want != "" && (err == nil ||
			err.Error() != tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// listing is a driver binary as buildImage sees one: called name, found as found
// says, run as guest, which prepares images of systems and lists images.
func listing(name, found, guest string, systems []string,
	images ...Image) *Selected {
	d := &Description{Name: name, BugURL: "https://example.com/bugs",
		Commands: []string{"run", "reap", "image-prepare"}}
	d.Capabilities.ImageOS, d.Capabilities.Images = systems, images
	d.Capabilities.DefaultImageOS = systems[0]
	fd := &Found{Name: name, Path: "/opt/warden-driver-" + name, Found: found}
	return &Selected{Found: fd, Bin: &Exec{Found: fd, Desc: d},
		Guest: config.GuestSpec{Kind: "vm", OS: guest, Arch: runtime.GOARCH}}
}

// cloudImages are the images of a driver that lists the Linux ones.
var cloudImages = []Image{{Name: "alpine:3.21", OS: "linux"},
	{Name: "ubuntu:22.04", OS: "linux"}, {Name: "ubuntu:24.04", OS: "linux"}}
