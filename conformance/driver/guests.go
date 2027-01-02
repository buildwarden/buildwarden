package driverconformance

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The tiers --tier names. Static and lifecycle are the suite's two tiers; a
// run of both is, by what its lifecycle covers, the smoke tier or the
// qualification tier of a run.
const (
	TierStatic    = "static"
	TierLifecycle = "lifecycle"
	TierAll       = "all"
)

// unlistedGuest is a guest OS no driver lists (DRV-84).
const unlistedGuest = "conformance-unlisted"

// smokeCases are the lifecycle cases of the smoke set, by name.
var smokeCases = []string{"probe", "sequence", "success", "stop", "kill"}

// scriptGuests are the guest OS values the suite has a build script for:
// POSIX sh for linux and darwin, PowerShell for windows.
var scriptGuests = []string{"linux", "darwin", "windows"}

// flagSet is a flag of the command line and whether it was given.
type flagSet struct {
	name string
	set  bool
}

// firstSet is the name of the first of flags that was given, or "".
func firstSet(flags ...flagSet) string {
	for _, f := range flags {
		if f.set {
			return f.name
		}
	}
	return ""
}

// Plan is a run of the suite as its command line asked for it.
type Plan struct {
	// Tier is TierStatic, TierLifecycle or TierAll.
	Tier string
	// Smoke is whether the lifecycle runs its smoke set only.
	Smoke bool
	// Listed are the guests the driver lists, and Guests the ones whose
	// lifecycle runs, both in the listed order. Guests is empty when the
	// lifecycle tier does not run.
	Listed, Guests []string
}

// Plan checks the run a command line asks for against the driver's describe
// and selects its guests: the ones o.Guests names, or with none named the
// first listed guest under o.Smoke and every listed guest otherwise. Its
// error is a refusal of the command line. When describe fails there is
// nothing to check against: the plan selects no guest, and the tiers report
// the failure.
func (s *Suite) Plan(tier string, o LifecycleOptions) (*Plan, error) {
	p := &Plan{Tier: tier, Smoke: o.Smoke}
	if tier == TierStatic {
		if f := firstSet(flagSet{"--smoke", o.Smoke},
			flagSet{"--guest", len(o.Guests) > 0}); f != "" {
			return nil, errors.New(f + " narrows the lifecycle tier, which --tier " +
				"static does not run")
		}
		return p, nil
	}
	if tier != TierLifecycle && tier != TierAll {
		return p, nil
	}
	if s.desc == nil {
		if _, failure := s.checkDescribe(); failure != "" {
			return p, nil
		}
	}
	p.Listed = s.desc.guestOS()
	guests, err := selectGuests(p.Listed, o)
	p.Guests = guests
	if err == nil {
		err = s.desc.checkImages(guests, o)
	}
	return p, err
}

// checkImages refuses an image given for a kind of guest that takes the other
// one: start.image is a VM guest's and start.base_image a container guest's,
// and an orchestrator sends only one of them. selected holds one guest when
// either is given (selectGuests).
func (d *description) checkImages(selected []string, o LifecycleOptions) error {
	if o.Image != "" && o.BaseImage != "" {
		return errors.New("--image is a VM guest's and --base-image a container " +
			"guest's; give the one of the guest that runs")
	}
	for _, f := range []struct{ name, value, kind, other string }{
		{"--image", o.Image, "vm", "a container guest's image is --base-image"},
		{"--base-image", o.BaseImage, "container", "a VM guest's image is --image"},
	} {
		if f.value != "" && !d.runs(f.kind, selected[0]) {
			return fmt.Errorf("%s: the driver lists no %s:%s guest; %s", f.name,
				f.kind, selected[0], f.other)
		}
	}
	return nil
}

// runs reports whether the driver lists a guest of kind and system.
func (d *description) runs(kind, system string) bool {
	return slices.ContainsFunc(d.Guests, func(g string) bool {
		return strings.HasPrefix(g, kind+":"+system+"/")
	})
}

// selectGuests are the guests of listed whose lifecycle runs under o, in
// the listed order, or the refusal of what o asks for.
func selectGuests(listed []string, o LifecycleOptions) ([]string, error) {
	for _, g := range o.Guests {
		if !slices.Contains(listed, g) {
			return nil, fmt.Errorf("--guest %q: the driver lists %s", g,
				strings.Join(listed, ", "))
		}
	}
	var selected []string
	switch {
	case len(o.Guests) > 0:
		for _, g := range listed {
			if slices.Contains(o.Guests, g) && !slices.Contains(selected, g) {
				selected = append(selected, g)
			}
		}
	case o.Smoke:
		selected = listed[:1]
	default:
		selected = listed
	}
	for _, g := range selected {
		if !slices.Contains(scriptGuests, g) {
			return nil, fmt.Errorf("guest %q: the suite has no build script for it "+
				"(it has one for linux, darwin and windows)", g)
		}
	}
	one := firstSet(flagSet{"--image", o.Image != ""},
		flagSet{"--base-image", o.BaseImage != ""},
		flagSet{"--exit-script", o.ExitScript != ""})
	if len(selected) > 1 && one != "" {
		return nil, errors.New(one + " is one guest's; with more than one guest, " +
			"run once for each with --guest")
	}
	return selected, nil
}

// Label names the run, for its first line of output: the smoke tier, the
// qualification tier (every listed guest, in full), a full run of fewer
// guests, or the lifecycle tier alone. It is "" when the lifecycle tier does
// not run.
func (p *Plan) Label() string {
	if len(p.Guests) == 0 {
		return ""
	}
	name := "full"
	switch {
	case p.Tier == TierLifecycle && p.Smoke:
		name = "lifecycle only, smoke set"
	case p.Tier == TierLifecycle:
		name = "lifecycle only"
	case p.Smoke:
		name = "smoke"
	case len(p.Guests) == len(p.Listed):
		name = "qualification"
	}
	noun := "guests"
	if p.Smoke && len(p.Guests) == 1 {
		noun = "guest"
	}
	return name + "; " + noun + " " + strings.Join(p.Guests, ", ")
}

// The verdicts of a guest.
const (
	VerdictPass        = "pass"
	VerdictFail        = "fail"
	VerdictNotRun      = "not run"
	VerdictNotSelected = "not selected"
)

// Verdict is what the lifecycle tier came to for one guest the driver lists.
type Verdict struct {
	Guest string
	// Verdict is one of the Verdict constants.
	Verdict string
	// Detail is, for a guest not run, the driver's message and fix; for one
	// that passed, the cases skipped with --skip, or "".
	Detail string
}

// String is the verdict's line of output.
func (v Verdict) String() string {
	line := "guest " + v.Guest + ": " + v.Verdict
	switch {
	case v.Detail == "":
	case v.Verdict == VerdictNotRun:
		line += ": " + v.Detail
	default:
		line += " (" + v.Detail + ")"
	}
	return line
}

// The exit codes of a run.
const (
	ExitPass   = 0
	ExitFailed = 1
	ExitNotRun = 3
)

// ExitCode is the exit code of a run with results and verdicts: ExitFailed
// when a check failed, ExitNotRun when none failed and a selected guest was
// not run, which is neither a pass nor a fail, and ExitPass otherwise. A
// guest not selected does not change it.
func ExitCode(results []Result, verdicts []Verdict) int {
	for _, r := range results {
		if r.Failure != "" {
			return ExitFailed
		}
	}
	for _, v := range verdicts {
		if v.Verdict == VerdictNotRun {
			return ExitNotRun
		}
	}
	return ExitPass
}

// scriptName is the name the suite stages a build script for guest under:
// the names warden uses for a guest asked for by flag.
func scriptName(guest string) string {
	if guest == "windows" {
		return "build.ps1"
	}
	return "build.sh"
}

// script is a build script for guest, for both a real guest and stubrelay,
// which reads only its "# stub:" lines: a comment in POSIX sh and in
// PowerShell alike. With sleep it waits mid-build after the marker; it exits
// with code. The PowerShell body, for a windows guest, does what the sh body
// does line for line.
func script(guest string, code int, sleep bool) string {
	if guest == "windows" {
		return powershellScript(code, sleep)
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\n# stub: output " + marker + "\necho " + marker + "\n")
	// A build reads its context only through the relay (http://cwd/), so
	// the input is fetched as a translated COPY fetches it, and the ledger
	// records it (the Inputs case).
	b.WriteString("warden-io fetch " + inputFile + " -o /tmp/" + inputFile +
		" >/dev/null 2>&1 || true\n")
	if sleep {
		b.WriteString("# stub: sleep 1h\nsleep 3600\n")
	}
	fmt.Fprintf(&b, "# stub: exit %d\nexit %d\n", code, code)
	return b.String()
}

// powershellScript is script's body for a windows guest. The fetch is in a
// try, with its streams discarded, so that neither a failed fetch nor a
// warden-io that is not there ends the script.
func powershellScript(code int, sleep bool) string {
	var b strings.Builder
	b.WriteString("# stub: output " + marker + "\nWrite-Output " + marker + "\n")
	b.WriteString("try { warden-io fetch " + inputFile + " -o (Join-Path $env:TEMP '" +
		inputFile + "') *> $null } catch { }\n")
	if sleep {
		b.WriteString("# stub: sleep 1h\nStart-Sleep -Seconds 3600\n")
	}
	fmt.Fprintf(&b, "# stub: exit %d\nexit %d\n", code, code)
	return b.String()
}

// checkGuests is the boot-free check of every guest the driver lists
// (DRV-84): a probe of run for each answers within 30 s with exit 0 and
// stopped, or exit 1 and a fixable error, as on a host that cannot run it,
// and creates nothing; a probe for a guest the driver does not list is
// refused with a fixable error that names the value.
func (s *Suite) checkGuests() (string, string) {
	for _, g := range s.desc.guestOS() {
		o := s.probe("run", map[string]any{"guest_os": g})
		switch {
		case o.timedOut:
			return "", fmt.Sprintf("a probe of run for guest %s did not end within "+
				"30 s", g)
		case o.code == 1 && o.errCode() == "fixable":
		case o.code != 0 || o.result["type"] != "stopped":
			return "", fmt.Sprintf("a probe of run for guest %s, which the driver "+
				"lists: exit %d, answer %v; want 0 and stopped, or 1 and a "+
				"fixable error", g, o.code, o.result)
		}
		if made := s.created(); made != "" {
			return "", fmt.Sprintf("a probe of run for guest %s created %s", g, made)
		}
	}
	o := s.probe("run", map[string]any{"guest_os": unlistedGuest})
	if msg := refusedUnlisted(o); msg != "" {
		return "", "a probe of run for guest " + unlistedGuest + ", which the driver " +
			"does not list: " + msg
	}
	if made := s.created(); made != "" {
		return "", "a probe of run for a guest the driver does not list created " + made
	}
	return "", ""
}

// refusedUnlisted says how o is not the refusal of the unlisted guest: exit
// 1 with a fixable error that names it. It is "" when it is.
func refusedUnlisted(o *outcome) string {
	if o.code == 1 && o.errCode() == "fixable" &&
		strings.Contains(o.errText(), unlistedGuest) {
		return ""
	}
	return fmt.Sprintf("exit %d, answer %v; want exit 1 and a fixable error naming it",
		o.code, o.result)
}
