package main

import "testing"

// DRV-87: a describe whose images the schema passes and the contract does not
// is refused.
func TestDescribedImagesRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		images []describedImage
		noCmd  bool
		want   string
	}{
		"a good list": {images: []describedImage{{Name: "a:1", OS: "linux"},
			{Name: "b", OS: "linux", Default: true},
			{Name: "c", OS: "windows", Default: true}}},
		"no image-prepare": {images: cloudImages, noCmd: true,
			want: "image-prepare is not listed"},
		"another system": {images: []describedImage{{Name: "a", OS: "macos"}},
			want: `a is for "macos", which is not in image_os`},
		"a name twice": {images: []describedImage{{Name: "a", OS: "linux"},
			{Name: "a", OS: "windows"}}, want: "a is given twice"},
		"two defaults": {images: []describedImage{{Name: "a", OS: "linux", Default: true},
			{Name: "b", OS: "linux", Default: true}},
			want: "b is a second default for linux"},
	} {
		d := listing("x", foundPATH, "linux", []string{"linux", "windows"},
			tc.images...).bin.desc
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
