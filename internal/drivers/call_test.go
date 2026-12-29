package drivers

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// describe is refused for each way it breaks DRV-38, naming what is wrong,
// and when it does not answer within 10 s (DRV-36), on a fake clock.
func TestDescribeRefusals(t *testing.T) {
	for variant, want := range map[string]string{
		"wrong-name": "name: the driver reports \"other\"",
		"no-reap":    "value must be 'reap'",
		"clash":      "flags: --timeout is warden's own flag on run",
		"bad-key":    "'vm.greeting' does not match",
		// The words selection gives the same reason in, one wording wherever it
		// is shown; it still names both sides' versions.
		"contract-9": "speaks driver contract 9, and warden speaks 1",
		"old-fields": "missing properties 'spec_version', 'host', 'guests'",
	} {
		t.Run(variant, func(t *testing.T) {
			wardentest.UseTestDriver(t, "WARDEN_TEST_DESCRIBE", variant)
			_, err := Describe(testFound(), time.After)
			// Each refusal names the driver's file, for the user to replace.
			if err == nil || !strings.Contains(err.Error(), want) ||
				!strings.Contains(err.Error(), wardentest.DriverPath) {
				t.Errorf("describe: %v, want %q and the driver's path", err, want)
			}
		})
	}
	t.Run("hang", func(t *testing.T) {
		wardentest.UseTestDriver(t, "WARDEN_TEST_DESCRIBE", "hang")
		clock := wardentest.NewFakeClock()
		done := make(chan error, 1)
		go func() { _, err := Describe(testFound(), clock.After); done <- err }()
		clock.Fire(t, describeLimit)
		if err := <-done; err == nil || !strings.Contains(err.Error(), "within 10s") {
			t.Errorf("describe that hangs: %v", err)
		}
	})
}

// Each exit code of a command maps to its error, and anything the contract
// does not allow is a defect of the driver, with its bug link and not
// warden's (DRV-21, DRV-22, DRV-66, DRV-67).
func TestCallExitCodes(t *testing.T) {
	for variant, check := range map[string]func(error) bool{
		"ok": func(err error) bool { return err == nil },
		"fixable": func(err error) bool {
			var fe *driver.FixableError
			return errors.As(err, &fe) && fe.Fix == "do what the test says"
		},
		"busy":   isDriverError(false),
		"exit-2": isDriverError(true),
		"exit-3": isDriverError(true),
		"exit-4": func(err error) bool {
			var fe *driver.FixableError
			return errors.As(err, &fe) && strings.Contains(err.Error(), "contract")
		},
		"exit-7":    isDriverError(true),
		"no-result": isDriverError(true),
		"not-json":  isDriverError(true),
	} {
		t.Run(variant, func(t *testing.T) {
			wardentest.UseTestDriver(t, "WARDEN_TEST_CALL", variant)
			d := describedTest(t, time.After)
			_, err := d.Call("doctor", map[string]any{"contract": 1}, CallOptions{})
			if !check(err) {
				t.Errorf("doctor exiting as %s: %v", variant, err)
			}
		})
	}
}

// doctor of a driver binary prints ok only when neither warden's part nor
// the driver's result is blocked, and fails when either is: a blocked doctor
// has no ok line (UX-09). A driver that lists no doctor has no result, so
// warden's part alone decides.
func TestDoctorBinaryOk(t *testing.T) {
	for _, tc := range []struct {
		name          string
		lists         bool
		call          string
		wardenBlocked bool
		failed        bool
	}{
		{"nothing blocked", true, "ok", false, false},
		{"warden's part blocked", true, "ok", true, true},
		{"the driver blocked", true, "blocked", false, true},
		{"both blocked", true, "blocked", true, true},
		{"no doctor listed", false, "ok", false, false},
		{"no doctor listed, warden's part blocked", false, "ok", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wardentest.UseTestDriver(t, "WARDEN_TEST_CALL", tc.call)
			d := describedTest(t, time.After)
			if !tc.lists {
				d.Desc.Commands = slices.DeleteFunc(slices.Clone(d.Desc.Commands),
					func(c string) bool { return c == "doctor" })
			}
			var out strings.Builder
			failed, err := HostCall{Config: &config.Config{},
				Driver: &Selected{Found: testFound(), Bin: d}}.Doctor(&out, tc.wardenBlocked)
			want := "ok\n"
			if tc.failed {
				want = ""
			}
			if err != nil || failed != tc.failed || out.String() != want {
				t.Errorf("doctor = %v, %v, printed %q; want %v, printed %q",
					failed, err, out.String(), tc.failed, want)
			}
		})
	}
}

// A probe of run that does not answer within 30 s is a defect (DRV-31).
func TestProbeLimit(t *testing.T) {
	wardentest.UseTestDriver(t, "WARDEN_TEST_RUN", "probe-hang")
	clock := wardentest.NewFakeClock()
	d := describedTest(t, clock.After)
	done := make(chan error, 1)
	go func() { done <- d.ProbeRun(&driver.Start{Contract: 1, Probe: true}) }()
	clock.Fire(t, ProbeLimit)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "within 30s") {
		t.Errorf("probe that hangs: %v", err)
	}
	wardentest.UseTestDriver(t, "WARDEN_TEST_RUN", "ok")
	if err := d.ProbeRun(&driver.Start{Contract: 1, Probe: true}); err != nil {
		t.Errorf("probe: %v", err)
	}
}

// A context, output or temporary path that is not UTF-8 is refused before a
// driver binary starts (DRV-19).
func TestUTF8Paths(t *testing.T) {
	for _, what := range []string{"context", "output", "temporary"} {
		err := CheckUTF8Paths(map[string]string{what: "/tmp/bad-\xff"})
		var fe *driver.FixableError
		if !errors.As(err, &fe) || !strings.Contains(err.Error(), what) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := CheckUTF8Paths(map[string]string{"context": "/tmp/ok-é"}); err != nil {
		t.Error(err)
	}
}

// [build] teardown_timeout: its default, a value, and each refusal with the
// key's own message as the file loads.
func TestTeardownTimeout(t *testing.T) {
	if (config.BuildSettings{}).Teardown() != 60*time.Second {
		t.Error("the default is not 60s")
	}
	for value, want := range map[string]string{
		`"90s"`:    "",
		`"soon"`:   `"soon" is not a duration`,
		`"0s"`:     `"0s" is below the minimum of 1s`,
		`"2h"`:     `"2h" is above the maximum of 1h`,
		`90`:       "90 is not a duration",
		`"999ms"`:  "below the minimum",
		`"1h"`:     "",
		`"1s"`:     "",
		`["90s"]`:  "is not a duration",
		`"-5s"`:    "below the minimum",
		`"1h0m1s"`: "above the maximum",
	} {
		wardentest.InConfigFiles(t, "[build]\nteardown_timeout = "+value+"\n")
		cfg, err := config.Load(wardentest.ConfigFlag())
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", value, err)
		case want == "":
			if cfg.Build.Teardown() <= 0 {
				t.Errorf("%s: %v", value, cfg.Build.Teardown())
			}
		case err == nil || !strings.Contains(err.Error(), want) ||
			!strings.Contains(err.Error(), "[build] teardown_timeout in "):
			t.Errorf("%s: %v, want %q", value, err, want)
		}
	}
}

// The copy of the contract's schema warden embeds is the specification's.
func TestDriverSchemaCopy(t *testing.T) {
	spec, err := os.ReadFile(filepath.Join("..", "..", "specs", "driver-contract",
		"v1.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(spec) != string(driverSchema) {
		t.Error("internal/drivers/driver-contract-v1.schema.json differs from the " +
			"specification's v1.schema.json")
	}
}

// A key is accepted in its place and refused out of it (DRV-38, DRV-C4): a
// common key under [driver], the relay's five included, and never as an
// override in the driver's own table.
func TestCheckKeyPlace(t *testing.T) {
	for _, tt := range []struct {
		key, want string
	}{
		{key: "driver.image_refresh_after"},
		{key: "driver.relay_shapes"},
		{key: "driver.relay_source"},
		{key: "driver.relay_verify"},
		{key: "driver.relay_memory_mb"},
		{key: "driver.relay_cpus"},
		{key: "driver.tst.own_key"},
		{key: "driver.tst.relay_shapes", want: "driver.tst.relay_shapes is the " +
			"override of a common key, which is listed as driver.relay_shapes"},
		{key: "driver.tst.relay_source", want: "is the override of a common key"},
		{key: "driver.tst.relay_verify", want: "is the override of a common key"},
		{key: "driver.tst.relay_memory_mb", want: "is the override of a common key"},
		{key: "driver.tst.relay_cpus", want: "is the override of a common key"},
		{key: "driver.relay_image",
			want: "driver.relay_image is not a common key of contract version 1"},
		{key: "runtime.relay_shapes", want: "is outside [driver] and [driver.tst]"},
	} {
		err := checkKeyPlace("tst", describedKey{Key: tt.key})
		switch {
		case tt.want == "" && err != nil:
			t.Errorf("%s: %v", tt.key, err)
		case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
			t.Errorf("%s: %v, want %q", tt.key, err, tt.want)
		}
	}
}

// testFound is the test driver, as found by path.
func testFound() *Found {
	return &Found{Name: "tst", Path: wardentest.DriverPath, Found: FoundByPath,
		Source: config.SourceFlag}
}

// describedTest is the test driver, described, with the clock after.
func describedTest(t *testing.T, after clock) *Exec {
	t.Helper()
	d, err := Describe(testFound(), time.After)
	if err != nil {
		t.Fatal(err)
	}
	d.after = after
	d.stdout, d.stderr = &strings.Builder{}, &strings.Builder{}
	return d
}

func isDriverError(bug bool) func(error) bool {
	return func(err error) bool {
		var de *Error
		return errors.As(err, &de) && de.Bug == bug &&
			(!bug || de.bugURL == "https://example.com/tst/bugs")
	}
}
