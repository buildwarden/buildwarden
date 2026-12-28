package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// imageNames are the images the fake prepares by name (DRV-87).
var imageNames = []string{"fake:1", "fake:2"}

// listedImages are describe's images, less what a fault changes.
func listedImages() []map[string]any {
	system := "linux"
	if fault == faultImageOS {
		system = "beos"
	}
	var out []map[string]any
	for _, n := range imageNames {
		i := map[string]any{"name": n, "os": system}
		if n == defaultImage() {
			i["default"] = true
		}
		out = append(out, i)
	}
	return out
}

func defaultImage() string { return os.Getenv("WARDEN_FAKE_DEFAULT_IMAGE") }

// imageFile is where the image name is prepared.
func imageFile(name string) string {
	return filepath.Join(imagesDir(), strings.ReplaceAll(name, ":", "_")+".img")
}

// checkForBuild refuses a request for a build's image that is not one the fake
// lists (DRV-88), and an update that is not for a build (DRV-90).
func checkForBuild(req *request) error {
	switch {
	case !req.ForBuild && req.Update:
		return invalid("update is set, and for_build is not")
	case req.ForBuild && (req.OS != "linux" ||
		!slices.Contains(imageNames, buildImage(req))):
		return invalid("for_build is set, and %q is not a %s image the fake lists",
			req.Source, req.OS)
	}
	return nil
}

// buildImage is the name of the image req asks for: its source, or the default.
func buildImage(req *request) string {
	if req.Source == "" {
		return defaultImage()
	}
	return req.Source
}

// probeImage answers whether a build's image is prepared (DRV-89).
func probeImage(req *request) (map[string]any, error) {
	path := imageFile(buildImage(req))
	if fault == faultImageProbe {
		return prepareImage(req)
	}
	if _, err := os.Stat(path); err != nil {
		path = "" // it can always be prepared
	}
	return map[string]any{"path": path}, nil
}

// prepareImage prepares a build's image, once however many ask for it at a
// time (DRV-88). An update always finds it to be the newest (DRV-90).
func prepareImage(req *request) (map[string]any, error) {
	name := buildImage(req)
	path := imageFile(name)
	if err := os.MkdirAll(imagesDir(), 0o700); err != nil {
		return nil, err
	}
	unlock, err := lockImage(path, name)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if _, err := os.Stat(path); err == nil {
		if req.Update {
			fmt.Fprintf(os.Stderr, "fake: %s is the newest\n", name)
		}
		return map[string]any{"path": path}, nil
	}
	fmt.Fprintf(os.Stderr, "fake: preparing %s\n", path)
	if gate := os.Getenv("WARDEN_FAKE_PREPARE_GATE"); gate != "" {
		for {
			if _, err := os.Stat(gate); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
		return nil, err
	}
	return map[string]any{"path": path}, nil
}

// lockImage makes the lock file of the image at path, waiting while another
// process has it.
func lockImage(path, name string) (func(), error) {
	lock, said := path+".lock", false
	for {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { _ = os.Remove(lock) }, nil
		}
		if !errors.Is(err, os.ErrExist) && !errors.Is(err, os.ErrPermission) {
			return nil, err // on Windows, one being removed is refused
		}
		if !said {
			fmt.Fprintf(os.Stderr, "fake: waiting for another to prepare %s\n", name)
			said = true
		}
		time.Sleep(10 * time.Millisecond)
	}
}
