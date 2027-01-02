// Command driver-conformance runs the driver contract's conformance suite
// (specs/driver-contract/v1.md) against a driver binary:
//
//	driver-conformance --driver <path> [--tier static|lifecycle|all]
//	    [--smoke] [--guest <os>]...
//	    [--driver-arg <flag>]... [--config-file <file>]
//	    [--base-image <ref>] [--image <image>] [--stub-relay]
//	    [--skip <case>]... [--exit-script <file>] [--case-deadline <duration>]
//
// The static tier needs nothing of the host; the lifecycle tier runs real
// builds, so it needs a host the driver runs on, and takes the driver's
// flags and a config file for that host. The lifecycle runs once for each
// guest OS selected: with --guest the ones named, otherwise every guest the
// driver lists, or under --smoke the first. A run of both tiers is the
// qualification tier when it runs every case for every listed guest, and the
// smoke tier under --smoke, which runs five cases: probe, sequence, success,
// stop and kill.
//
// It prints the run's line, one line per check with the requirements the
// check holds the driver to, and one verdict line per guest the driver
// lists: pass, fail, not run (the driver refused the guest's probe with
// something the caller can fix, such as a host that cannot run it) or not
// selected. It exits 0 when no check failed and every selected guest passed,
// 1 when a check failed, 2 for a command line it refuses, and 3 when no
// check failed and a selected guest was not run.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	driverconformance "github.com/buildwarden/buildwarden/conformance/driver"
)

// list is a repeatable flag.
type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

func main() {
	path := flag.String("driver", "", "the driver binary, warden-driver-<name>")
	tier := flag.String("tier", "all", "the tiers to run: static, lifecycle or all")
	var o driverconformance.LifecycleOptions
	var args, skip, guests list
	flag.BoolVar(&o.Smoke, "smoke", false, "run the smoke set of the lifecycle tier: "+
		"probe, sequence, success, stop, kill")
	flag.Var(&guests, "guest", "a guest OS whose lifecycle runs (repeated; default: "+
		"with --smoke the first the driver lists, otherwise every one it lists)")
	flag.Var(&args, "driver-arg", "a flag of the driver's, passed on in args (repeated)")
	flag.StringVar(&o.ConfigFile, "config-file", "", "a config file for this host, "+
		"passed on as config_file")
	flag.StringVar(&o.BaseImage, "base-image", "", "what a container guest's build runs "+
		"in (start.base_image)")
	flag.StringVar(&o.Image, "image", "", "what a VM guest boots (start.image)")
	flag.BoolVar(&o.StubRelay, "stub-relay", false,
		"the driver runs stubrelay, which writes no ledger: skip the ledger checks")
	flag.Var(&skip, "skip", "a lifecycle case not to run on this host (repeated)")
	exitScript := flag.String("exit-script", "", "a build script that ends the "+
		"environment without completing, for the exited case")
	flag.DurationVar(&o.CaseDeadline, "case-deadline", 0, "how long a lifecycle "+
		"case may run before it fails as hung and the tier ends (default: the "+
		"slowest case's worst path, "+
		driverconformance.DefaultCaseDeadline(60*time.Second).String()+")")
	flag.Parse()
	if *path == "" {
		fmt.Fprintln(os.Stderr, "driver-conformance: --driver is required")
		os.Exit(2)
	}
	o.DriverArgs, o.Skip, o.Guests = args, skip, guests
	if *exitScript != "" {
		data, err := os.ReadFile(*exitScript)
		if err != nil {
			fmt.Fprintln(os.Stderr, "driver-conformance:", err)
			os.Exit(2)
		}
		o.ExitScript = string(data)
	}
	s, err := driverconformance.New(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "driver-conformance:", err)
		os.Exit(2)
	}
	plan, err := s.Plan(*tier, o)
	if err != nil {
		_ = s.Close()
		fmt.Fprintln(os.Stderr, "driver-conformance:", err)
		os.Exit(2)
	}
	if label := plan.Label(); label != "" {
		fmt.Println("run: " + label)
	}
	var results []driverconformance.Result
	var verdicts []driverconformance.Verdict
	if *tier == driverconformance.TierStatic || *tier == driverconformance.TierAll {
		results = s.Static()
		report("static", results)
	}
	if *tier == driverconformance.TierLifecycle || *tier == driverconformance.TierAll {
		var cases []driverconformance.Result
		cases, verdicts = s.Lifecycle(o)
		report("lifecycle", cases)
		results = append(results, cases...)
	}
	for _, v := range verdicts {
		fmt.Println(v)
	}
	_ = s.Close()
	os.Exit(driverconformance.ExitCode(results, verdicts))
}

// report prints one line per result of tier, a lifecycle case's with its
// guest.
func report(tier string, results []driverconformance.Result) {
	for _, r := range results {
		status := "ok  "
		switch {
		case r.Failure != "":
			status = "FAIL"
		case r.Skipped != "":
			status = "skip"
		}
		name := tier
		if r.Guest != "" {
			name += "[" + r.Guest + "]"
		}
		fmt.Printf("%s %s: %s (%s)", status, name, r.Check, strings.Join(r.Requirements,
			", "))
		if msg := r.Failure + r.Skipped; msg != "" {
			fmt.Printf(": %s", msg)
		}
		fmt.Println()
	}
}
