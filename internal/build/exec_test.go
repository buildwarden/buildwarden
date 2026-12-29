package build

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// What warden reads from a describe's guests: a build of the driver, named
// with no guest asked for, runs the first, whose system start asks for; and
// one vm: guest anywhere in the list makes the driver a VM driver, which
// start.vm is sent to. The systems are no longer a list of warden's: a guest
// asked for is held to the whole list (TestNamedGuests).
func TestGuestsDecideOSAndVM(t *testing.T) {
	for _, tc := range []struct {
		name   string
		guests []string
		system string
		vm     bool
	}{
		{"a VM driver", []string{"vm:linux/arm64", "vm:windows/arm64"},
			"linux", true},
		{"a container driver", []string{"container:linux/amd64"},
			"linux", false},
		{"both kinds", []string{"container:linux/amd64", "vm:windows/amd64",
			"vm:linux/amd64"}, "linux", true},
		{"one system on two architectures", []string{"vm:darwin/arm64",
			"vm:darwin/amd64"}, "darwin", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desc := wardentest.Description("ok")
			desc["guests"] = tc.guests
			out, err := json.Marshal(desc)
			if err != nil {
				t.Fatal(err)
			}
			d, err := drivers.ParseDescription(out, "tst")
			if err != nil {
				t.Fatal(err)
			}
			caps := d.Caps()
			c := &drivers.Choice{Named: true, Candidates: []drivers.Candidate{{Name: "tst"}}, Driver: &drivers.Selected{
				Found: &drivers.Found{Name: "tst"}, Bin: &drivers.Exec{Desc: d}}}
			if err := c.RequireFit(&config.Config{}, drivers.ThisHost()); err != nil {
				t.Fatal(err)
			}
			st := newStart(&config.Config{}, unflagged(), &driver.BuildRequest{GuestOS: c.Driver.Guest.OS}, caps,
				"", "", "")
			if st.GuestOS != tc.system || (st.VM != nil) != tc.vm || caps.VM() != tc.vm {
				t.Errorf("start asks for %q with vm %+v; want %q, vm sent: %v",
					st.GuestOS, st.VM, tc.system, tc.vm)
			}
		})
	}
}

// A build over the exec transport: the claim at the reported endpoint,
// claimed and environment-started, stop on completion and stopped.
func TestExecBuild(t *testing.T) {
	e := newExecTest(t)
	e.begin()
	e.claimStarted(t)
	e.sess.done <- nil
	out := e.end(t)
	if out.err != nil || out.Leftovers || !out.claimed {
		t.Errorf("outcome %+v", out)
	}
	if !strings.Contains(e.requests(t), `"claim_token":"token"`) {
		t.Errorf("run was not sent start: %s", e.requests(t))
	}
}

// A driver that writes a line that is not a message, or ends with neither
// stopped nor failed, is killed and its build reaped with the record's
// values (DRV-54, DRV-60); a reap that fails keeps the record and lock.
func TestExecDefectsAreReaped(t *testing.T) {
	for _, tc := range []struct{ run, reap string }{
		{"noise", "ok"}, {"early", "ok"}, {"noise", "fail"},
	} {
		t.Run(tc.run+" reap "+tc.reap, func(t *testing.T) {
			e := newExecTest(t, "WARDEN_TEST_RUN", tc.run, "WARDEN_TEST_REAP", tc.reap)
			e.begin()
			out := e.end(t)
			var de *drivers.Error
			if !errors.As(out.err, &de) || !de.Bug {
				t.Fatalf("outcome %v, want a driver defect", out.err)
			}
			reqs := e.requests(t)
			if !strings.Contains(reqs, `reap {"args":["--greeting=hi"],`+
				`"build_id":"k3v9x2ab","config_file":"/the/build/warden.toml",`+
				`"contract":1,"state_file":"/locks/build-tst-k3v9x2ab.state",`+
				`"tmpdir":"/the/build/tmp"}`) {
				t.Errorf("reap's request: %s", reqs)
			}
			if out.Leftovers != (tc.reap == "fail") {
				t.Errorf("leftovers %v with a reap that did %s", out.Leftovers,
					tc.reap)
			}
		})
	}
}

// A driver that does not stop within the teardown wait is killed and
// reaped; a reap that does not finish within the same wait is killed, and
// the record and lock stay (DRV-52).
func TestExecTeardownWait(t *testing.T) {
	e := newExecTest(t, "WARDEN_TEST_RUN", "no-stop", "WARDEN_TEST_REAP", "hang")
	e.begin()
	e.claimStarted(t)
	e.sess.done <- nil
	e.clock.Fire(t, config.DefaultTeardown)
	e.clock.Fire(t, config.DefaultTeardown)
	out := e.end(t)
	if out.err != nil || out.teardownErr == nil || !out.Leftovers {
		t.Errorf("outcome %+v: want the build's result, the defect beside it and "+
			"its leftovers kept", out)
	}
}

// A second signal kills the driver and reaps; a third kills that reap
// (DRV-52).
func TestExecSecondSignal(t *testing.T) {
	e := newExecTest(t, "WARDEN_TEST_RUN", "no-stop", "WARDEN_TEST_REAP", "hang")
	e.begin()
	e.claimStarted(t)
	e.signals <- os.Interrupt
	e.asked(t, config.DefaultTeardown) // the teardown wait starts on stop
	e.signals <- syscall.SIGTERM
	e.asked(t, config.DefaultTeardown) // the reap's
	e.signals <- os.Interrupt
	out := e.end(t)
	if !out.interrupted || !out.Leftovers {
		t.Errorf("outcome %+v, want interrupted with leftovers", out)
	}
}

// A driver's failed ends the build with its error; no reap runs (DRV-54).
func TestExecFailed(t *testing.T) {
	e := newExecTest(t, "WARDEN_TEST_RUN", "failed")
	e.begin()
	out := e.end(t)
	var fe *driver.FixableError
	if !errors.As(out.err, &fe) || fe.Fix != "install one" {
		t.Errorf("outcome %v", out.err)
	}
	if strings.Contains(e.requests(t), "reap ") {
		t.Errorf("a driver that failed was reaped: %s", e.requests(t))
	}
}

// attach is sent the record's values and its exit code is the shell's
// (DRV-28, DRV-60).
func TestExecAttach(t *testing.T) {
	log := filepath.Join(t.TempDir(), "requests")
	wardentest.UseTestDriver(t, "WARDEN_TEST_LOG", log)
	d := describedTest(t, time.After)
	p := &Prepared{sd: &drivers.Selected{Found: d.Found, Bin: d}, id: "k3v9x2ab",
		live: &drivers.LiveBuild{Record: drivers.Record{Driver: "tst", ID: "k3v9x2ab",
			ConfigFile: "/the/build/warden.toml", Args: []string{"--greeting=hi"}}}}
	code, err := attach(p)
	if err != nil || code != 5 {
		t.Errorf("attach: %d, %v; want the shell's 5", code, err)
	}
	data, _ := os.ReadFile(log)
	var req map[string]any
	if err := json.Unmarshal([]byte(strings.TrimPrefix(strings.TrimSpace(string(data)),
		"attach ")), &req); err != nil {
		t.Fatal(err)
	}
	if req["config_file"] != "/the/build/warden.toml" || req["build_id"] != "k3v9x2ab" {
		t.Errorf("attach's request %v", req)
	}
}

// execTest is a build sequence over the exec transport with the test driver.
type execTest struct {
	*sequenceTest
	peer *drivers.Peer
	log  string
}

func newExecTest(t *testing.T, vars ...string) *execTest {
	t.Helper()
	log := filepath.Join(t.TempDir(), "requests")
	wardentest.UseTestDriver(t, append([]string{"WARDEN_TEST_LOG", log}, vars...)...)
	st := newSequenceTest(nil, 0)
	d := describedTest(t, st.clock.After)
	rec := drivers.Record{Driver: "tst", ID: "k3v9x2ab", Path: wardentest.DriverPath,
		TempDir: "/the/build/tmp", ConfigFile: "/the/build/warden.toml",
		Args: []string{"--greeting=hi"}}
	peer := drivers.NewPeer(d, rec, "/locks/build-tst-k3v9x2ab.state")
	st.seq.peer = peer
	return &execTest{sequenceTest: st, peer: peer, log: log}
}

// asked waits until a timer of d is asked for, and does not fire it.
func (e *execTest) asked(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case got := <-e.clock.Asked:
		if got != d {
			t.Fatalf("timer of %s asked for, want %s", got, d)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no timer of %s was asked for", d)
	}
}

// requests is what the test driver logged of the requests it was sent.
func (e *execTest) requests(t *testing.T) string {
	t.Helper()
	data, _ := os.ReadFile(e.log)
	return string(data)
}
