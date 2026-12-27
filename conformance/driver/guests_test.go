package driverconformance

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// twoGuests makes the fake list windows after linux.
const twoGuests = "WARDEN_FAKE_SECOND_GUEST=windows"

// fakeWith is the suite against the fake with env set for it.
func fakeWith(t *testing.T, env ...string) *Suite {
	t.Helper()
	s := fakeSuite(t)
	s.env = env
	t.Cleanup(func() { stopStubRelays(s.tmp) })
	return s
}

// quick are the lifecycle's options for the fake with stubrelay.
func quick(o LifecycleOptions) LifecycleOptions {
	o.StubRelay, o.Teardown, o.CaseDeadline = true, 20*time.Second, 2*time.Minute
	return o
}

// casesOf are the names of the cases results holds for guest, in order.
func casesOf(results []Result, guest string) []string {
	var out []string
	for _, r := range results {
		if r.Guest == guest {
			out = append(out, r.Check)
		}
	}
	return out
}

// allBut are the names of every lifecycle case but keep.
func allBut(keep ...string) []string {
	var out []string
	for _, c := range lifecycleCases {
		if !slices.Contains(keep, c.name) {
			out = append(out, c.name)
		}
	}
	return out
}

func noFailure(t *testing.T, results []Result) {
	t.Helper()
	for _, r := range results {
		if r.Failure != "" {
			t.Errorf("%s[%s]: %s", r.Check, r.Guest, r.Failure)
		}
	}
}

// listing is a suite whose describe lists a guest of each of systems.
func listing(systems ...string) *Suite {
	d := &description{}
	for _, system := range systems {
		d.Guests = append(d.Guests, "vm:"+system+"/arm64")
	}
	return &Suite{desc: d}
}

// The command line's refusals, the guests a run selects and its label.
func TestPlan(t *testing.T) {
	both := []string{"linux", "windows"}
	for _, tc := range []struct {
		name   string
		listed []string
		tier   string
		o      LifecycleOptions
		label  string
		guests []string
		err    string
	}{
		{name: "smoke", listed: both, tier: TierAll, o: LifecycleOptions{Smoke: true},
			label: "smoke; guest linux", guests: []string{"linux"}},
		{name: "qualification", listed: both, tier: TierAll,
			label: "qualification; guests linux, windows", guests: both},
		{name: "a system two guests have runs once",
			listed: []string{"linux", "windows", "linux"}, tier: TierAll,
			label: "qualification; guests linux, windows", guests: both},
		{name: "one listed guest is a qualification", listed: []string{"darwin"},
			tier: TierAll, label: "qualification; guests darwin",
			guests: []string{"darwin"}},
		{name: "full", listed: both, tier: TierAll,
			o:     LifecycleOptions{Guests: []string{"linux"}},
			label: "full; guests linux", guests: []string{"linux"}},
		{name: "lifecycle only", listed: both, tier: TierLifecycle,
			label: "lifecycle only; guests linux, windows", guests: both},
		{name: "lifecycle only, smoke set", listed: both, tier: TierLifecycle,
			o:     LifecycleOptions{Smoke: true},
			label: "lifecycle only, smoke set; guest linux", guests: []string{"linux"}},
		{name: "smoke of two guests, in the listed order", listed: both, tier: TierAll,
			o:     LifecycleOptions{Smoke: true, Guests: []string{"windows", "linux"}},
			label: "smoke; guests linux, windows", guests: both},
		{name: "a guest named twice runs once", listed: both, tier: TierAll,
			o:     LifecycleOptions{Guests: []string{"windows", "windows"}},
			label: "full; guests windows", guests: []string{"windows"}},
		{name: "static", listed: both, tier: TierStatic},
		{name: "an unlisted guest", listed: both, tier: TierAll,
			o:   LifecycleOptions{Guests: []string{"plan9"}},
			err: `--guest "plan9": the driver lists linux, windows`},
		{name: "smoke with static", listed: both, tier: TierStatic,
			o:   LifecycleOptions{Smoke: true},
			err: "--smoke narrows the lifecycle tier, which --tier static does not run"},
		{name: "guest with static", listed: both, tier: TierStatic,
			o:   LifecycleOptions{Guests: []string{"linux"}},
			err: "--guest narrows the lifecycle tier, which --tier static does not run"},
		{name: "image with two guests", listed: both, tier: TierAll,
			o: LifecycleOptions{Image: "an-image"},
			err: "--image is one guest's; with more than one guest, run once for " +
				"each with --guest"},
		{name: "base image with two guests", listed: both, tier: TierLifecycle,
			o: LifecycleOptions{BaseImage: "alpine"},
			err: "--base-image is one guest's; with more than one guest, run once " +
				"for each with --guest"},
		{name: "exit script with two guests", listed: both, tier: TierAll,
			o: LifecycleOptions{ExitScript: "exit"},
			err: "--exit-script is one guest's; with more than one guest, run once " +
				"for each with --guest"},
		{name: "image with one guest", listed: both, tier: TierAll,
			o: LifecycleOptions{Image: "an-image", ExitScript: "exit",
				Guests: []string{"windows"}},
			label: "full; guests windows", guests: []string{"windows"}},
		{name: "a guest with no script, by default", listed: []string{"linux", "freebsd"},
			tier: TierAll,
			err: `guest "freebsd": the suite has no build script for it (it has one ` +
				`for linux, darwin and windows)`},
		{name: "a guest with no script, named", listed: []string{"linux", "freebsd"},
			tier: TierLifecycle, o: LifecycleOptions{Guests: []string{"freebsd"}},
			err: `guest "freebsd": the suite has no build script for it (it has one ` +
				`for linux, darwin and windows)`},
		{name: "a guest with no script, the others named",
			listed: []string{"linux", "freebsd"}, tier: TierAll,
			o:     LifecycleOptions{Guests: []string{"linux"}},
			label: "full; guests linux", guests: []string{"linux"}},
		{name: "a guest with no script, smoke of the first",
			listed: []string{"linux", "freebsd"}, tier: TierAll,
			o:     LifecycleOptions{Smoke: true},
			label: "smoke; guest linux", guests: []string{"linux"}},
		{name: "a guest with no script, static", listed: []string{"linux", "freebsd"},
			tier: TierStatic},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := listing(tc.listed...).Plan(tc.tier, tc.o)
			if tc.err != "" {
				if err == nil || err.Error() != tc.err {
					t.Fatalf("Plan = %v, want the refusal %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if p.Label() != tc.label || !slices.Equal(p.Guests, tc.guests) {
				t.Errorf("label %q, guests %v; want %q, %v", p.Label(), p.Guests,
					tc.label, tc.guests)
			}
		})
	}
}

// Each kind of guest takes its own image, as an orchestrator sends it; the other
// one, or both, is refused before anything runs.
func TestPlanImages(t *testing.T) {
	const both = "--image is a VM guest's and --base-image a container guest's; " +
		"give the one of the guest that runs"
	for _, tc := range []struct {
		name, listed string
		o            LifecycleOptions
		err          string
	}{
		{"a VM's image", "vm:linux/arm64", LifecycleOptions{Image: "a.qcow2"}, ""},
		{"a container's image", "container:linux/arm64",
			LifecycleOptions{BaseImage: "alpine"}, ""},
		{"a VM's image for a container", "container:linux/arm64",
			LifecycleOptions{Image: "a.qcow2"}, "--image: the driver lists no vm:linux " +
				"guest; a container guest's image is --base-image"},
		{"a container's image for a VM", "vm:linux/arm64",
			LifecycleOptions{BaseImage: "alpine"}, "--base-image: the driver lists no " +
				"container:linux guest; a VM guest's image is --image"},
		{"both for a VM", "vm:linux/arm64",
			LifecycleOptions{Image: "a.qcow2", BaseImage: "alpine"}, both},
		{"both for a container", "container:linux/arm64",
			LifecycleOptions{Image: "a.qcow2", BaseImage: "alpine"}, both},
	} {
		s := &Suite{desc: &description{Guests: []string{tc.listed}}}
		got := ""
		if _, err := s.Plan(TierAll, tc.o); err != nil {
			got = err.Error()
		}
		if got != tc.err {
			t.Errorf("%s: Plan = %q, want %q", tc.name, got, tc.err)
		}
	}
}

// The exit code: 1 when a check failed, 3 when none failed and a selected
// guest was not run, 0 otherwise; a guest not selected does not change it.
func TestExitCode(t *testing.T) {
	ok, failed := Result{Check: "a"}, Result{Check: "b", Failure: "broken"}
	skipped := Result{Check: "c", Skipped: "not here"}
	pass := Verdict{Guest: "linux", Verdict: VerdictPass}
	notRun := Verdict{Guest: "windows", Verdict: VerdictNotRun, Detail: "no host"}
	notSelected := Verdict{Guest: "windows", Verdict: VerdictNotSelected}
	for _, tc := range []struct {
		name     string
		results  []Result
		verdicts []Verdict
		want     int
	}{
		{"static only", []Result{ok, skipped}, nil, 0},
		{"static failed", []Result{ok, failed}, nil, 1},
		{"every guest passed", []Result{ok}, []Verdict{pass}, 0},
		{"a guest not selected", []Result{ok}, []Verdict{pass, notSelected}, 0},
		{"a guest not run", []Result{ok, skipped}, []Verdict{pass, notRun}, 3},
		{"a check failed and a guest not run", []Result{failed}, []Verdict{pass, notRun},
			1},
	} {
		if got := ExitCode(tc.results, tc.verdicts); got != tc.want {
			t.Errorf("%s: exit %d, want %d", tc.name, got, tc.want)
		}
	}
}

// A verdict's line of output.
func TestVerdictLine(t *testing.T) {
	for want, v := range map[string]Verdict{
		"guest linux: pass": {Guest: "linux", Verdict: VerdictPass},
		"guest linux: pass (skipped with --skip: shell, exited)": {Guest: "linux",
			Verdict: VerdictPass, Detail: "skipped with --skip: shell, exited"},
		"guest linux: fail": {Guest: "linux", Verdict: VerdictFail},
		"guest windows: not run: no Hyper-V here enable it": {Guest: "windows",
			Verdict: VerdictNotRun, Detail: "no Hyper-V here enable it"},
		"guest windows: not selected": {Guest: "windows", Verdict: VerdictNotSelected},
	} {
		if got := v.String(); got != want {
			t.Errorf("verdict line %q, want %q", got, want)
		}
	}
}

// Use case 1, the smoke tier: exactly the five cases of the smoke set for
// the first listed guest, no line for another case, and the other listed
// guest not selected.
func TestSmokeFake(t *testing.T) {
	hermetic(t)
	s := fakeWith(t, twoGuests)
	results, verdicts := s.Lifecycle(quick(LifecycleOptions{Smoke: true}))
	noFailure(t, results)
	if got := casesOf(results, "linux"); !slices.Equal(got, smokeCases) ||
		len(results) != len(smokeCases) {
		t.Errorf("the smoke run's cases are %v of %d results, want %v for linux alone",
			got, len(results), smokeCases)
	}
	want := []Verdict{{Guest: "linux", Verdict: VerdictPass},
		{Guest: "windows", Verdict: VerdictNotSelected}}
	if !slices.Equal(verdicts, want) || ExitCode(results, verdicts) != ExitPass {
		t.Errorf("verdicts %v, exit %d; want %v, 0", verdicts,
			ExitCode(results, verdicts), want)
	}
}

// Use cases 2 and 3, the qualification tier: every case once for each
// listed guest, the windows guest's builds staged as build.ps1 and played by
// stubrelay from the PowerShell body's directives.
func TestQualificationFake(t *testing.T) {
	hermetic(t)
	s := fakeWith(t, twoGuests)
	results, verdicts := s.Lifecycle(quick(LifecycleOptions{}))
	noFailure(t, results)
	every := allBut()
	for _, g := range []string{"linux", "windows"} {
		if got := casesOf(results, g); !slices.Equal(got, every) {
			t.Errorf("guest %s ran %v, want every case", g, got)
		}
	}
	want := []Verdict{{Guest: "linux", Verdict: VerdictPass},
		{Guest: "windows", Verdict: VerdictPass}}
	if !slices.Equal(verdicts, want) || ExitCode(results, verdicts) != ExitPass {
		t.Errorf("verdicts %v, exit %d; want %v, 0", verdicts,
			ExitCode(results, verdicts), want)
	}
	for name, wantSome := range map[string]bool{"build.sh": true, "build.ps1": true} {
		staged, _ := filepath.Glob(filepath.Join(s.scratch, "builds", "*", name))
		if (len(staged) > 0) != wantSome {
			t.Errorf("%d builds staged %s", len(staged), name)
		}
	}
}

// A full run of fewer guests than the driver lists: the guest left out is
// not selected, and the cases named with --skip are on the verdict's line.
func TestFullRunOfOneGuest(t *testing.T) {
	hermetic(t)
	s := fakeWith(t, twoGuests)
	results, verdicts := s.Lifecycle(quick(LifecycleOptions{Guests: []string{"linux"},
		Skip: []string{"shell", "exited", "not a case"}}))
	noFailure(t, results)
	if got := casesOf(results, "linux"); !slices.Equal(got, allBut()) ||
		len(casesOf(results, "windows")) != 0 {
		t.Errorf("the run's cases for linux are %v, for windows %v", got,
			casesOf(results, "windows"))
	}
	want := []Verdict{{Guest: "linux", Verdict: VerdictPass,
		Detail: "skipped with --skip: shell, exited"},
		{Guest: "windows", Verdict: VerdictNotSelected}}
	if !slices.Equal(verdicts, want) || ExitCode(results, verdicts) != ExitPass {
		t.Errorf("verdicts %v, exit %d; want %v, 0", verdicts,
			ExitCode(results, verdicts), want)
	}
}

// A guest whose probe the driver refuses with a fixable error is not run:
// none of its other cases starts, its verdict carries the driver's message,
// the other guest passes and the exit code is 3. With --skip probe its
// cases run, and fail.
func TestGuestNotRun(t *testing.T) {
	hermetic(t)
	env := []string{twoGuests, "WARDEN_FAKE_CANNOT_RUN=windows"}
	t.Run("not run", func(t *testing.T) {
		s := fakeWith(t, env...)
		results, verdicts := s.Lifecycle(quick(LifecycleOptions{Smoke: true,
			Guests: []string{"linux", "windows"}}))
		noFailure(t, results)
		if got := casesOf(results, "windows"); !slices.Equal(got, []string{"probe"}) {
			t.Errorf("the guest not run has the cases %v, want its probe alone", got)
		}
		if len(verdicts) != 2 || verdicts[0] != (Verdict{Guest: "linux",
			Verdict: VerdictPass}) || verdicts[1].Verdict != VerdictNotRun ||
			!strings.Contains(verdicts[1].Detail, "this host cannot run a windows guest") {
			t.Errorf("verdicts %v", verdicts)
		}
		if got := ExitCode(results, verdicts); got != ExitNotRun {
			t.Errorf("exit %d, want 3", got)
		}
		if made := s.created(); made != "" {
			t.Errorf("the run left %s", made)
		}
	})
	t.Run("with --skip probe", func(t *testing.T) {
		s := fakeWith(t, env...)
		results, verdicts := s.Lifecycle(quick(LifecycleOptions{Smoke: true,
			Guests: []string{"windows"}, Skip: []string{"probe", "stop", "kill"}}))
		failed := 0
		for _, r := range results {
			if r.Failure != "" {
				failed++
			}
		}
		if failed != 2 || verdicts[1] != (Verdict{Guest: "windows",
			Verdict: VerdictFail}) || ExitCode(results, verdicts) != ExitFailed {
			t.Errorf("%d cases failed of %v, verdicts %v", failed, results, verdicts)
		}
	})
}

// A flag the driver refuses in the guest's probe is, to the suite, the same
// refusal as a host that cannot run the guest: not run, with the driver's
// message, which names the flag.
func TestBadDriverArgIsNotRun(t *testing.T) {
	hermetic(t)
	s := fakeWith(t)
	results, verdicts := s.Lifecycle(quick(LifecycleOptions{Smoke: true,
		DriverArgs: []string{"--conformance-undeclared=1"}}))
	noFailure(t, results)
	if len(verdicts) != 1 || verdicts[0].Verdict != VerdictNotRun ||
		!strings.Contains(verdicts[0].Detail, "--conformance-undeclared") ||
		ExitCode(results, verdicts) != ExitNotRun {
		t.Errorf("verdicts %v, exit %d", verdicts, ExitCode(results, verdicts))
	}
}

// The guest's self-test: each check of DRV-84 and DRV-44 fails under the
// fake's fault that breaks what it checks.
func TestGuestSelfTest(t *testing.T) {
	hermetic(t)
	t.Run("a listed guest refused with an internal error", func(t *testing.T) {
		s := fakeWith(t, "WARDEN_FAKE_FAULT=listed-guest-internal-error")
		results, verdicts := s.Lifecycle(quick(LifecycleOptions{Skip: allBut("probe")}))
		if results[0].Check != "probe" || results[0].Failure == "" ||
			verdicts[0].Verdict != VerdictFail ||
			ExitCode(results, verdicts) != ExitFailed {
			t.Errorf("results %v, verdicts %v: want the probe failed, not the guest "+
				"not run", results, verdicts)
		}
	})
	t.Run("linux reported whatever was asked", func(t *testing.T) {
		s := fakeWith(t, twoGuests, "WARDEN_FAKE_FAULT=report-linux-guest")
		results, verdicts := s.Lifecycle(quick(LifecycleOptions{
			Guests: []string{"windows"}, Skip: allBut("sequence")}))
		var sequence Result
		for _, r := range results {
			if r.Check == "sequence" {
				sequence = r
			}
		}
		if !strings.Contains(sequence.Failure, "DRV-44") ||
			!slices.Contains(sequence.Requirements, "DRV-44") ||
			verdicts[1].Verdict != VerdictFail {
			t.Errorf("sequence %+v, verdicts %v: want it failed at relay-started, "+
				"naming DRV-44", sequence, verdicts)
		}
	})
	t.Run("an unlisted guest accepted in a build only", func(t *testing.T) {
		s := fakeWith(t, "WARDEN_FAKE_FAULT=accept-unlisted-guest-in-build")
		for _, r := range s.Static() {
			if r.Check == "guests" && r.Failure != "" {
				t.Errorf("the static guests check: %s", r.Failure)
			}
		}
		results, _ := s.Lifecycle(quick(LifecycleOptions{Skip: allBut("probe"),
			Teardown: 3 * time.Second}))
		if results[0].Check != "probe" || results[0].Failure == "" ||
			!slices.Contains(results[0].Requirements, "DRV-84") {
			t.Errorf("probe %+v: want it failed, naming DRV-84", results[0])
		}
		if made := s.created(); made != "" {
			t.Errorf("the run left %s", made)
		}
	})
}

// The lifecycle against the vz driver built for the host, which cannot run
// here (off an Apple Silicon Mac the stand-in for its bindings, on one a
// build that is not signed): its one guest, darwin, is not run, and nothing
// is created.
func TestLifecycleVZNotRun(t *testing.T) {
	hermetic(t)
	s, err := New(filepath.Join(bin, exe("warden-driver-vz")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	results, verdicts := s.Lifecycle(LifecycleOptions{Teardown: 20 * time.Second,
		CaseDeadline: 2 * time.Minute})
	noFailure(t, results)
	if len(verdicts) != 1 || verdicts[0].Guest != "darwin" ||
		verdicts[0].Verdict != VerdictNotRun || verdicts[0].Detail == "" ||
		ExitCode(results, verdicts) != ExitNotRun {
		t.Errorf("verdicts %v, exit %d; want darwin not run, 3", verdicts,
			ExitCode(results, verdicts))
	}
	if made := s.created(); made != "" {
		t.Errorf("the run created %s", made)
	}
}

// The Exited case's script: the one given, for any guest; else skipped under
// stubrelay, the suite's own for linux and darwin, and for a windows guest a
// failure that says what to give.
func TestExitScript(t *testing.T) {
	for _, tc := range []struct {
		name, guest, given string
		stub               bool
		body, skip, fail   string
	}{
		{name: "given, windows", guest: "windows", given: "Stop-Computer -Force\n",
			body: "Stop-Computer -Force\n"},
		{name: "given, under stubrelay", guest: "linux", given: "halt\n", stub: true,
			body: "halt\n"},
		{name: "stubrelay", guest: "windows", stub: true,
			skip: "stubrelay plays no environment that can end"},
		{name: "linux", guest: "linux", body: "#!/bin/sh\nkill -9 1\npoweroff -f\n"},
		{name: "darwin", guest: "darwin", body: "#!/bin/sh\nkill -9 1\npoweroff -f\n"},
		{name: "windows", guest: "windows",
			fail: "the suite has no script that ends a windows guest; give " +
				"--exit-script, or --skip exited"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := &lifecycle{guest: tc.guest,
				o: LifecycleOptions{ExitScript: tc.given, StubRelay: tc.stub}}
			body, skip, fail := l.exitScript()
			if body != tc.body || skip != tc.skip || fail != tc.fail {
				t.Errorf("exitScript = %q, %q, %q; want %q, %q, %q", body, skip, fail,
					tc.body, tc.skip, tc.fail)
			}
		})
	}
}

// The script of each guest family is staged under the name of its language
// and carries the same directives for stubrelay, line for line.
func TestScriptsCarryTheSameDirectives(t *testing.T) {
	directives := func(body string) []string {
		var out []string
		for _, line := range strings.Split(body, "\n") {
			if strings.HasPrefix(line, "# stub:") {
				out = append(out, line)
			}
		}
		return out
	}
	for guest, name := range map[string]string{"linux": "build.sh", "darwin": "build.sh",
		"windows": "build.ps1"} {
		if got := scriptName(guest); got != name {
			t.Errorf("a %s guest's script is staged as %s, want %s", guest, got, name)
		}
	}
	for _, sleep := range []bool{false, true} {
		sh, ps := script("linux", 3, sleep), script("windows", 3, sleep)
		if sh != script("darwin", 3, sleep) {
			t.Error("darwin's script is not linux's")
		}
		if sh == ps || !slices.Equal(directives(sh), directives(ps)) ||
			len(directives(sh)) < 2 {
			t.Errorf("the directives differ:\n%s\n%s", sh, ps)
		}
	}
}

// The body of the host's own shell, run by it with a stand-in warden-io
// first on PATH, prints the marker and exits with the code asked for:
// PowerShell's on Windows, POSIX sh's elsewhere. No Windows guest runs the
// PowerShell body in this suite's own tests: no driver binary boots one.
func TestScriptRunsInItsShell(t *testing.T) {
	dir := t.TempDir()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		writeFake(t, filepath.Join(dir, "warden-io.cmd"), "@echo off\r\nexit 1\r\n")
		file := filepath.Join(dir, scriptName("windows"))
		writeFake(t, file, script("windows", 3, false))
		cmd = exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass",
			"-File", file)
	} else {
		writeFake(t, filepath.Join(dir, "warden-io"), "#!/bin/sh\nexit 1\n")
		file := filepath.Join(dir, scriptName("linux"))
		writeFake(t, file, script("linux", 3, false))
		cmd = exec.Command("/bin/sh", file)
	}
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+
		os.Getenv("PATH"))
	out, err := cmd.Output()
	var exit *exec.ExitError
	code := 0
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	}
	if code != 3 || !strings.Contains(string(out), marker) {
		t.Errorf("the script exited %d (%v) and printed %q; want 3 and the marker",
			code, err, out)
	}
}

// After a case hung for one guest, the cases of a later guest are not run:
// each fails saying so, but for the ones --skip names, and the guest's
// verdict is fail.
func TestHungCaseEndsLaterGuests(t *testing.T) {
	l := &lifecycle{guest: "windows", o: LifecycleOptions{Smoke: true,
		Skip: []string{"kill"}}, held: map[string]*buildRun{}}
	results, hung := l.runCases("stop")
	if hung != "stop" || !slices.Equal(casesOf(results, "windows"), smokeCases) {
		t.Fatalf("hung %q, cases %v", hung, casesOf(results, "windows"))
	}
	for _, r := range results {
		want := "not run: the stop case hung"
		if r.Check == "kill" {
			want = ""
		}
		if r.Failure != want {
			t.Errorf("%s: failure %q, want %q", r.Check, r.Failure, want)
		}
	}
	if v := l.verdict(results); v != (Verdict{Guest: "windows", Verdict: VerdictFail}) {
		t.Errorf("verdict %v, want fail", v)
	}
}
