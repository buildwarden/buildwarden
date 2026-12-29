package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// vmEnv makes the fake's guests virtual machines, and a build's input the
// script the sandbox's scriptFile writes.
func (e *e2e) vmEnv(more ...string) []string {
	return append([]string{"WARDEN_FAKE_VM=1", "WARDEN_DOCKERFILE=",
		"WARDEN_SCRIPT=" + e.scriptFile()}, more...)
}

func (e *e2e) scriptFile() string {
	e.t.Helper()
	path := filepath.Join(e.ctx, "build.sh")
	if err := os.WriteFile(path, []byte("# stub: output started\n"), 0o600); err != nil {
		e.t.Fatal(err)
	}
	return path
}

// fakeImage is where the fake prepares its image name.
func (e *e2e) fakeImage(name string) string {
	return filepath.Join(e.tmp, "warden-fake", "images",
		strings.ReplaceAll(name, ":", "_")+".img")
}

// imageLines are the image's lines among warden's and the fake's, in order.
func imageLines(stderr string) string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(stderr, "\r\n", "\n"), "\n") {
		for _, p := range []string{"[warden] image: ", "fake: preparing ", "fake: probe: ",
			"fake: image ", "fake: fake:"} {
			if strings.HasPrefix(l, p) {
				out = append(out, l)
			}
		}
	}
	return strings.Join(out, "\n")
}

func wantLines(t *testing.T, stderr string, want ...string) {
	t.Helper()
	if got, w := imageLines(stderr), strings.Join(want, "\n"); got != w {
		t.Errorf("the image's lines:\n%s\nwant:\n%s\nstderr:\n%s", got, w, stderr)
	}
}

// A named image is prepared once: the first build's run is probed with an image
// to come before it is prepared, and the next build's with the file, which it
// boots with no second image-prepare.
func TestE2EImageByName(t *testing.T) {
	e := newE2E(t)
	path := e.fakeImage("fake:1")
	env := e.vmEnv("WARDEN_IMAGE=fake:1")
	_, stderr, code := e.run("", env, e.buildArgs()...)
	wantExit(t, code, 0, stderr)
	wantLines(t, stderr,
		`fake: probe: image="" image_pending=true`,
		"[warden] image: fake:1 is not prepared on this machine; preparing it now "+
			"(--no-auto-prepare turns this off)",
		"fake: preparing "+path,
		"[warden] image: fake:1, prepared: "+path,
		"fake: image "+path)
	input := strings.Index(stderr, "[warden] input: script ")
	if input < 0 || input > strings.Index(stderr, "[warden] image: ") {
		t.Errorf("the image's lines do not follow the input's:\n%s", stderr)
	}

	_, stderr, code = e.run("", env, e.buildArgs()...)
	wantExit(t, code, 0, stderr)
	probe := "fake: probe: image=" + quoted(path) + " image_pending=false"
	wantLines(t, stderr, probe,
		"[warden] image: fake:1, already prepared: "+path, "fake: image "+path)

	t.Run("auto-update", func(t *testing.T) {
		_, stderr, code := e.run("", env, e.buildArgs("--auto-update")...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, probe,
			"[warden] image: fake:1: looking for a newer one (--auto-update)",
			"fake: fake:1 is the newest",
			"[warden] image: fake:1, prepared: "+path, "fake: image "+path)
	})
	t.Run("auto_update set aside", func(t *testing.T) {
		conf := filepath.Join(e.root, "warden.toml")
		if err := os.WriteFile(conf, []byte("[vm]\nauto_update = true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(conf)
		_, stderr, code := e.run("", env, e.buildArgs("--no-auto-prepare")...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, probe, "[warden] image: fake:1, already prepared: "+path+
			" (not checked for a newer one: --no-auto-prepare)", "fake: image "+path)
	})
	t.Run("a file", func(t *testing.T) {
		_, stderr, code := e.run("", e.vmEnv("WARDEN_IMAGE="+path), e.buildArgs()...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, probe, "fake: image "+path)
	})
	t.Run("a file, with --auto-update", func(t *testing.T) {
		_, stderr, code := e.run("", e.vmEnv("WARDEN_IMAGE="+path),
			e.buildArgs("--auto-update")...)
		wantExit(t, code, 1, stderr)
		wantIn(t, "stderr", stderr, "this build's image is a file")
	})
	// A container's image is a reference, whatever the driver lists.
	t.Run("a container guest", func(t *testing.T) {
		env := append(e.vmEnv("WARDEN_IMAGE=fake:1"), "WARDEN_FAKE_VM=")
		_, stderr, code := e.run("", env, e.buildArgs()...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, `fake: probe: image="" image_pending=false`)
		_, stderr, code = e.run("", env, e.buildArgs("--no-auto-prepare")...)
		wantExit(t, code, 1, stderr)
		wantIn(t, "stderr", stderr, "--no-auto-prepare requires a driver that runs "+
			"virtual machines")
	})
}

func quoted(path string) string {
	return `"` + strings.ReplaceAll(path, `\`, `\\`) + `"`
}

// A build that names no image is prepared the driver's default, which the
// driver finds itself: start does not name it.
func TestE2EDefaultImage(t *testing.T) {
	e := newE2E(t)
	path := e.fakeImage("fake:2")
	env := e.vmEnv("WARDEN_FAKE_DEFAULT_IMAGE=fake:2")
	_, stderr, code := e.run("", env, e.buildArgs()...)
	wantExit(t, code, 0, stderr)
	wantLines(t, stderr,
		`fake: probe: image="" image_pending=true`,
		"[warden] image: the fake driver's default image is not prepared on this machine; "+
			"preparing it now (--no-auto-prepare turns this off)",
		"fake: preparing "+path,
		"[warden] image: the fake driver's default image, prepared: "+path)
	_, stderr, code = e.run("", env, e.buildArgs()...)
	wantExit(t, code, 0, stderr)
	wantLines(t, stderr, `fake: probe: image="" image_pending=false`,
		"[warden] image: the fake driver's default image, already prepared: "+path)

	t.Run("none, and no default", func(t *testing.T) {
		_, stderr, code := e.run("", e.vmEnv(), e.buildArgs()...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, `fake: probe: image="" image_pending=false`)
	})
}

// What stops a build before its image is prepared makes nothing: no image and
// no output directory.
func TestE2EImageRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		says []string
	}{
		{"preparing is off", []string{"WARDEN_IMAGE=fake:1"}, []string{"--no-auto-prepare"},
			[]string{"the image fake:1 (WARDEN_IMAGE) is not prepared on this machine, and " +
				"--no-auto-prepare is set", "run warden image prepare --driver fake fake:1, " +
				"or drop --no-auto-prepare"}},
		// The driver's own checks come before the download.
		{"the host cannot run it", []string{"WARDEN_IMAGE=fake:1",
			"WARDEN_FAKE_CANNOT_RUN=linux"}, nil,
			[]string{"this host cannot run a linux guest"}},
		{"a mistyped name", []string{"WARDEN_IMAGE=fkae:1"}, nil,
			[]string{"name fake:1 or fake:2, or correct the path"}},
		{"both flags", []string{"WARDEN_IMAGE=fake:1"},
			[]string{"--no-auto-prepare", "--auto-update"},
			[]string{"--no-auto-prepare and --auto-update are both set"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newE2E(t)
			_, stderr, code := e.run("", e.vmEnv(tc.env...), e.buildArgs(tc.args...)...)
			wantExit(t, code, 1, stderr)
			wantIn(t, "stderr", stderr, tc.says...)
			for _, p := range []string{e.out(), filepath.Dir(e.fakeImage("fake:1"))} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Errorf("%s is there (%v)", p, err)
				}
			}
			e.noLeftovers(0)
		})
	}
}

// The command that the refusal of a missing image gives prepares it for the
// build that was refused.
func TestE2EPrepareAsTold(t *testing.T) {
	e := newE2E(t)
	_, stderr, code := e.run("", e.vmEnv(), "image", "prepare", "--driver", "fake", "fake:1")
	wantExit(t, code, 0, stderr)
	_, stderr, code = e.run("", e.vmEnv("WARDEN_IMAGE=fake:1"),
		e.buildArgs("--no-auto-prepare")...)
	wantExit(t, code, 0, stderr)
	wantIn(t, "stderr", stderr, "image: fake:1, already prepared: "+e.fakeImage("fake:1"))
}
