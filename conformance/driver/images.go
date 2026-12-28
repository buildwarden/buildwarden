package driverconformance

import (
	"fmt"
	"slices"
)

// imagesFor are the images the driver lists for a guest of the system guestOS,
// whose darwin image_os writes macos (DRV-87).
func (d *description) imagesFor(guestOS string) []image {
	if guestOS == "darwin" {
		guestOS = "macos"
	}
	var out []image
	for _, i := range d.Capabilities.Images {
		if i.OS == guestOS {
			out = append(out, i)
		}
	}
	return out
}

// noImages is why the checks of images by name do not apply.
const noImages = "the driver lists no images"

// checkImages: a driver that lists images lists image-prepare, each image's
// system is one of image_os, none is given twice, and no system has two
// defaults (DRV-87). The schema holds the form of a name.
func (s *Suite) checkImages() (string, string) {
	list := s.desc.Capabilities.Images
	if len(list) == 0 {
		return noImages, ""
	}
	if !s.lists("image-prepare") {
		return "", "capabilities.images is given, and image-prepare is not listed"
	}
	defaults := map[string]string{}
	for n, i := range list {
		if !slices.Contains(s.desc.Capabilities.ImageOS, i.OS) {
			return "", fmt.Sprintf("the image %s is for %q, which is not in image_os",
				i.Name, i.OS)
		}
		if slices.ContainsFunc(list[:n], func(j image) bool { return j.Name == i.Name }) {
			return "", fmt.Sprintf("the image %s is given twice", i.Name)
		}
		if first := defaults[i.OS]; i.Default && first != "" {
			return "", fmt.Sprintf("%s and %s are both the default for %s", first,
				i.Name, i.OS)
		}
		if i.Default {
			defaults[i.OS] = i.Name
		}
	}
	return "", ""
}

// checkImageProbes: the probe of image-prepare for a build answers for each
// listed image, and for a default when none is named, within 30 s: a path, none,
// or a fixable error (DRV-89). It creates nothing.
func (s *Suite) checkImageProbes() (string, string) {
	if len(s.desc.Capabilities.Images) == 0 {
		return noImages, ""
	}
	for _, i := range s.desc.Capabilities.Images {
		if msg := s.probeImage(i.OS, i.Name); msg != "" {
			return "", msg
		}
		if i.Default {
			if msg := s.probeImage(i.OS, ""); msg != "" {
				return "", msg
			}
		}
	}
	return "", ""
}

// probeImage probes image-prepare for a build with source, and says what is
// wrong with the answer.
func (s *Suite) probeImage(system, source string) string {
	what := fmt.Sprintf("a probe of image-prepare for a build, os %s, source %q", system,
		source)
	o := s.probe("image-prepare", map[string]any{"os": system, "source": source,
		"for_build": true})
	switch {
	case o.timedOut:
		return what + ", did not end within 30 s"
	case o.code == 1 && o.errCode() == "fixable":
	case o.code != 0 || o.result == nil:
		return fmt.Sprintf("%s: exit %d, answer %v; want 0 and a result, or 1 and a "+
			"fixable error", what, o.code, o.result)
	}
	if made := s.created(); made != "" {
		return what + ", created " + made
	}
	return ""
}

// checkImagePending: a probe of run whose image is still to be prepared is
// answered like any other, for each guest the driver lists images for (DRV-91).
func (s *Suite) checkImagePending() (string, string) {
	if len(s.desc.Capabilities.Images) == 0 {
		return noImages, ""
	}
	for _, g := range s.desc.guestOS() {
		if len(s.desc.imagesFor(g)) == 0 {
			continue
		}
		o := s.probe("run", map[string]any{"guest_os": g, "image_pending": true})
		switch {
		case o.timedOut:
			return "", fmt.Sprintf("a probe of run for guest %s with image_pending did "+
				"not end within 30 s", g)
		case o.code == 1 && o.errCode() == "fixable":
		case o.code != 0 || o.result["type"] != "stopped":
			return "", fmt.Sprintf("a probe of run for guest %s with image_pending: exit "+
				"%d, answer %v; want 0 and stopped, or 1 and a fixable error", g, o.code,
				o.result)
		}
	}
	return "", ""
}
