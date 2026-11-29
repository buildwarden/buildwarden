package container

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/buildwarden/buildwarden/driver"
)

// runtimes are the runtimes the container driver supports, in the order
// detection prefers them: finch first, then podman before docker, the open
// source and free one where both answer. A runtime named by a flag, a
// variable, a config file or a state file is one of these or is refused
// (resolveRuntime).
var runtimes = []string{"finch", "podman", "docker"}

// lookPath finds a runtime on PATH, for detection and for the check of a
// named runtime. Tests limit it to their fake runtimes' directory, which
// PATH alone cannot do on Windows, where PATH keeps System32 for the fakes'
// interpreter and System32 can hold the host's own docker.exe (TEST-04).
var lookPath = exec.LookPath

// The sources the kit gives the container driver's settings when they were
// not read from a file: the flag and the two variables.
const (
	cliFromFlag       = "--runtime"
	cliFromEnv        = "WARDEN_CTR_CLI"
	relayImageFromEnv = "WARDEN_IMAGE"
)

// keyInFile words a source the kit gives for a key read from a file,
// "<file> [table] key", as the driver's messages put it: "[table] key in
// <file>". Another source is returned as it is.
func keyInFile(source string) string {
	i := strings.LastIndex(source, " [")
	if i < 0 {
		return source
	}
	return source[i+1:] + " in " + source[:i]
}

// supportedRuntime returns the member of runtimes that v equals. The
// comparison is exact, and what is returned is the list's own string, never
// v: no text from a flag, a variable or a file reaches exec.
func supportedRuntime(v string) (string, bool) {
	for _, name := range runtimes {
		if v == name {
			return name, true
		}
	}
	return "", false
}

// runtimeNames lists runtimes in prose, the last after conj: "finch, podman
// or docker".
func runtimeNames(conj string) string {
	last := len(runtimes) - 1
	return strings.Join(runtimes[:last], ", ") + " " + conj + " " + runtimes[last]
}

// resolveRuntime returns the container runtime to run: the one set names
// when it is a supported runtime, the detected one when none does, each
// candidate given answerTimeout; doctor detects the same way
// (doctorRuntime), so it reports the runtime a build runs on. Another
// value is refused here, before anything is looked up, run or created, and
// so are settings that could not be read: in reap and attach they are
// resolved on this first read (DRV-C10). It never chooses a runtime that
// is down: clean, reap and attach start nothing.
func resolveRuntime(set driver.Settings) (string, error) {
	rt, _, err := resolveRuntimeFor(set, false)
	return rt, err
}

// resolveBuildRuntime is resolveRuntime for run and its probe. With none
// named and none up, a finch whose VM is stopped is the runtime when
// start_finch_vm is true, startVM saying its start is pending for run's
// first engine call (checkEngine); with it false, detection's error names
// the setting, in the probe (Decision 7). A runtime that is up is chosen
// over starting finch.
func resolveBuildRuntime(set driver.Settings) (rt string, startVM bool, err error) {
	return resolveRuntimeFor(set, true)
}

// resolveRuntimeFor is resolveRuntime, and resolveBuildRuntime for a build.
func resolveRuntimeFor(set driver.Settings, build bool) (string, bool, error) {
	v, _ := set.String("runtime")
	if err := set.Err(); err != nil {
		return "", false, err
	}
	if v == "" {
		rt, installed, finch := detect()
		if rt != "" {
			return rt, false, nil
		}
		offWhere := ""
		if build && finch.state == vmStopped {
			start, where := startFinchVM(set)
			if start {
				return "finch", true, nil
			}
			offWhere = where
		}
		return "", false, detectionError(installed, finch, offWhere)
	}
	if name, ok := supportedRuntime(v); ok {
		return name, false, nil
	}
	return "", false, unsupportedRuntime(v, set.Source("runtime"))
}

// checkNamedRuntime refuses the runtime rt that set names, when it does,
// unless it is on PATH: a value the user provided that cannot be used is an
// error before any work, never replaced by detection (Decision 26,
// Behaviour 20). It makes no engine call; a named runtime whose engine is
// down fails the build's first one (checkEngine), and doctor asks it
// (doctorRuntime) (r4, CI repair). A runtime set does not name was detected,
// and detection has asked its engine. run's probe calls it.
func checkNamedRuntime(rt string, set driver.Settings) error {
	if v, _ := set.String("runtime"); v == "" {
		return nil
	}
	if _, err := lookPath(rt); err != nil {
		setting, other := namedRuntimeFix(set.Source("runtime"))
		return driver.Fixable(runtimeInstallHint(rt)+", "+other,
			"%s names the container runtime %s, which is not installed "+
				"(not found on PATH)", setting, rt)
	}
	return nil
}

// doctorRuntime is doctor's runtime: the one the build would run on, and
// its health check, and a note to print under it. A named runtime is
// refused unless it is on PATH and answers its check within doctorTimeout;
// an error names where it was named. With none named, it is detected as a
// build detects it, with answerTimeout per candidate, so doctor and the
// build choose the same runtime; the one detection chooses has answered
// within answerTimeout, less than doctorTimeout, and is not asked again.
// When detection finds none up, each installed candidate is asked once
// more, in detection's order, with doctorTimeout: the first that answers is
// one builds skip, and doctor is blocked with the slow hint
// (answeredSlowly); when none does, with detection's error. Its worst case
// is detection's three queries and the three re-asks (Decision 26, r4).
//
// Doctor never starts finch's VM (Decision 6). A stopped one is the runtime
// a build would start when start_finch_vm is true: doctor reports it, with
// the note, and is not blocked; with the setting false it is blocked, as
// the build would fail. A detected finch is re-asked only when its query
// timed out: a VM whose state finch gave is not slow. One whose state
// only the re-ask gave is slow: Running is answeredSlowly's, Stopped with
// the setting true stoppedSlowly's, as builds that name nothing skip it.
func doctorRuntime(set driver.Settings) (rt, note string, err error) {
	v, _ := set.String("runtime")
	if err := set.Err(); err != nil {
		return "", "", err
	}
	if v == "" {
		return doctorDetect(set)
	}
	rt, err = resolveRuntime(set)
	if err != nil {
		return "", "", err
	}
	if err := checkNamedRuntime(rt, set); err != nil {
		return "", "", err
	}
	if checksVMStatus(rt) {
		vm := finchVMState(doctorTimeout)
		if vm.state == vmRunning {
			return rt, "", nil
		}
		note, offWhere := stoppedFinchNote(vm, set)
		if note != "" {
			return rt, note, nil
		}
		return "", "", namedFinchVMError(set.Source("runtime"), vm, offWhere)
	}
	if !runtimeAnswers(rt, doctorTimeout) {
		setting, other := namedRuntimeFix(set.Source("runtime"))
		return "", "", driver.Fixable(runtimeStartHint(rt)+", "+other,
			"%s names the container runtime %s, which is installed but not running "+
				"(`%s` failed)", setting, rt, versionCommand(rt))
	}
	return rt, "", nil
}

// doctorDetect is doctorRuntime with none named.
func doctorDetect(set driver.Settings) (rt, note string, err error) {
	rt, installed, finch := detect()
	if rt != "" {
		return rt, "", nil
	}
	if note, _ := stoppedFinchNote(finch, set); note != "" {
		return "finch", note, nil
	}
	for _, name := range installed {
		if !checksVMStatus(name) {
			if runtimeAnswers(name, doctorTimeout) {
				return "", "", answeredSlowly(name)
			}
			continue
		}
		if !finch.timedOut {
			continue
		}
		if finch = finchVMState(doctorTimeout); finch.state == vmRunning {
			return "", "", answeredSlowly(name)
		}
		// A stopped VM a build would start, but whose state only the
		// re-ask gave: a build's 3 s query times out and passes finch
		// over, so doctor does not vouch for it (Decision 26's rule, as
		// for Running above).
		if note, _ := stoppedFinchNote(finch, set); note != "" {
			return "", "", stoppedSlowly(finch)
		}
	}
	_, offWhere := stoppedFinchNote(finch, set)
	return "", "", detectionError(installed, finch, offWhere)
}

// stoppedSlowly is doctor's error for a finch that detection passed over
// because its `finch vm status` timed out, and whose re-ask then said its
// VM is stopped, with start_finch_vm true: a build that names it starts
// the VM at its first engine call, which waits doctorTimeout; one that
// names nothing skips it.
func stoppedSlowly(vm finchVM) error {
	return driver.Fixable(nameItFix("finch")+"; a build that names it starts its VM",
		"container runtime finch answered `finch vm status` (%s) after more "+
			"than %s, so builds skip it", vm.state, seconds(answerTimeout))
}

// stoppedFinchNote is, for a finch whose VM vm says is stopped, doctor's
// note when start_finch_vm is true; when it is false, the note is "" and
// offWhere is where it is set. For any other state both are "".
func stoppedFinchNote(vm finchVM, set driver.Settings) (note, offWhere string) {
	if vm.state != vmStopped {
		return "", ""
	}
	start, where := startFinchVM(set)
	if !start {
		return "", where
	}
	return "finch's VM is stopped; a build starts it ([driver.container] " +
		"start_finch_vm is true, " + where + "); to start it now: finch vm start", ""
}

// answeredSlowly is doctor's error for the runtime name that detection
// passed over but that answered doctor's re-ask: it is up, and a build
// runs on it only when it is named.
func answeredSlowly(name string) error {
	return driver.Fixable(nameItFix(name),
		"container runtime %s is running but answered after more than %s, "+
			"so builds skip it", name, seconds(answerTimeout))
}

// nameItFix is the fix that names the runtime name at each level.
func nameItFix(name string) string {
	return fmt.Sprintf("name it: --runtime %s, WARDEN_CTR_CLI=%s or "+
		"[driver.container] cli = %q", name, name, name)
}

// seconds words d in seconds, as messages put it: "3 s".
func seconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', -1, 64) + " s"
}

// namedRuntimeFix words where the runtime was named, as checkNamedRuntime's
// message puts it, and the fix that names another there.
func namedRuntimeFix(source string) (setting, other string) {
	switch source {
	case cliFromFlag:
		return cliFromFlag, "or pass --runtime another runtime, or leave it out"
	case cliFromEnv:
		return cliFromEnv, "or set WARDEN_CTR_CLI to another runtime, or unset it"
	}
	return keyInFile(source), "or set it to another runtime, or remove it"
}

// runtimeInstallHint is how to install the runtime name.
func runtimeInstallHint(name string) string {
	switch name {
	case "finch":
		return "install Finch (brew install --cask finch && finch vm init)"
	case "podman":
		return "install Podman"
	default:
		return "install Docker"
	}
}

// unsupportedRuntime is the error for a runtime in effect that is not one of
// runtimes. It names the level that set the value and gives the fix for that
// level. The value is printed once, quoted: it may come from a file someone
// else wrote, and %q keeps control characters out of the terminal. Nothing
// else in the message or the fix is taken from the value.
func unsupportedRuntime(value, source string) error {
	var setting, set, orNot string
	switch source {
	case cliFromFlag:
		setting, set, orNot = cliFromFlag, "pass --runtime ", ", or leave it out"
	case cliFromEnv:
		setting, set, orNot = cliFromEnv, "set WARDEN_CTR_CLI to ", ", or unset it"
	default:
		setting, set = keyInFile(source), "set it to "
		orNot = ", or remove it; --runtime with one of those replaces it " +
			"for one command"
	}
	what := "the container driver supports " + runtimeNames("and")
	fix := set + runtimeNames("or") + orNot
	// TRANSITIONAL(runtime-former-values): a value that ran before this
	// check existed gets a message that says what to change.
	if formerWhat, formerFix, ok := formerRuntimeValue(value); ok {
		what, fix = formerWhat, set+formerFix
	}
	return driver.Fixable(fix, "%s is %q; %s", setting, value, what)
}

// detectRuntime probes for a working container runtime, in runtimes'
// order, and explains the fix when none answers. It starts nothing.
func detectRuntime() (string, error) {
	rt, installed, finch := detect()
	if rt == "" {
		return "", detectionError(installed, finch, "")
	}
	return rt, nil
}

// detect asks each installed runtime, in runtimes' order, its check with
// answerTimeout, and returns the first that answers, "" when none does,
// the ones installed up to it, and what finch's VM state query said when
// finch was asked it (finchHasVM).
func detect() (string, []string, finchVM) {
	var installed []string
	var finch finchVM
	for _, name := range runtimes {
		if _, err := lookPath(name); err != nil {
			continue
		}
		installed = append(installed, name)
		if checksVMStatus(name) {
			if finch = finchVMState(answerTimeout); finch.state == vmRunning {
				return name, installed, finch
			}
			continue
		}
		if runtimeAnswers(name, answerTimeout) {
			return name, installed, finch
		}
	}
	return "", installed, finch
}

// detectionError is the error for a detection that found no runtime up,
// the runtimes in installed installed. When finch was asked its VM's
// state, it is the first installed, and the error is finch's (Decision 5),
// offWhere as finchVMProblem takes it.
func detectionError(installed []string, finch finchVM, offWhere string) error {
	if len(installed) == 0 {
		return driver.Fixable(
			"install Finch (brew install --cask finch && finch vm init), "+
				"Podman or Docker, or use a VM driver (--driver qemu or vz)",
			"no container runtime found (tried finch, podman, docker)")
	}
	if finch.asked {
		what, fix := finchVMProblem(finch, offWhere)
		msg := "container runtime finch is installed but " + what
		if others := installed[1:]; len(others) > 0 {
			msg += "; also installed, not running: " + strings.Join(others, ", ")
		}
		return driver.Fixable(fix, "%s", msg)
	}
	// Installed but not answering: almost always its VM or daemon is down.
	return notAnswering(installed[0], strings.Join(installed, ", "))
}

// answerTimeout bounds detection's version query, per candidate, for a
// build and for doctor alike, so both choose the same runtime.
// doctorTimeout bounds the query of a named runtime by doctor and by the
// build's first engine call (checkEngine), and doctor's re-ask of each
// candidate when detection finds none up (doctorRuntime): they have the
// time to wait for an engine that is slow to answer. Tests shorten them.
var (
	answerTimeout = 3 * time.Second
	doctorTimeout = 10 * time.Second
)

// versionQuery is the command that asks the runtime name for its engine's
// version: the cheapest call that reaches the engine and fails when the
// engine is down, where `info` makes the engine walk its storage and
// plugins and can take longer than the timeout on a host whose engine is up
// (Decision 26, r4). docker exits non-zero when its daemon does not answer.
// podman fails the same way when its machine is stopped (macOS, Windows);
// on Linux it has no server, and the template falls back to the client's
// version. It is finch's query only on Linux, where finch has no VM
// (finchHasVM): on macOS, finch v1.19.0's `version` (and its `info`)
// starts a stopped VM and exits 0 once it is up, about 12 s later, so it
// is not a check there (finch-version-starts-vm). finch has no
// Server.Version, and older releases have no --format, so it is run bare.
func versionQuery(name string) []string {
	if name == "finch" {
		return []string{"version"}
	}
	return []string{"version", "--format", "{{.Server.Version}}"}
}

// versionCommand is versionQuery as a user would type it, for messages.
func versionCommand(name string) string {
	args := versionQuery(name)
	if len(args) > 1 {
		return name + " " + args[0] + " " + args[1] + " '" + args[2] + "'"
	}
	return name + " " + args[0]
}

// checksVMStatus is whether the runtime name is checked by its VM's state
// (finchVMState), not by its version query: finch where it has a VM.
func checksVMStatus(name string) bool { return name == "finch" && finchHasVM }

// checkQuery is the runtime name's check: `vm status` for finch with a VM,
// else its version query.
func checkQuery(name string) []string {
	if checksVMStatus(name) {
		return []string{"vm", "status"}
	}
	return versionQuery(name)
}

// checkCommand is the runtime name's check as a user would type it, for
// messages: `finch vm status` or its version query.
func checkCommand(name string) string {
	if checksVMStatus(name) {
		return name + " " + strings.Join(checkQuery(name), " ")
	}
	return versionCommand(name)
}

// runtimeAnswers reports whether name is up within timeout: for finch with
// a VM, whether `finch vm status` says Running; for another, whether its
// version query succeeds and prints a version: an empty one is a docker
// whose Server section is empty, not an engine that is up. A query that
// exits 0 and prints a version while a child it left holds stdout ends in
// exec.ErrWaitDelay, and its engine is up.
func runtimeAnswers(name string, timeout time.Duration) bool {
	if checksVMStatus(name) {
		return finchVMState(timeout).state == vmRunning
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, versionQuery(name)...)
	// A child of the runtime's CLI (finch's limactl, say) can outlive it
	// when it is killed and hold stdout open; WaitDelay stops Output
	// waiting for it.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return false
	}
	return strings.TrimSpace(string(out)) != ""
}

// finchHasVM is whether finch runs in a VM on this host, by its platform:
// on macOS and Windows it does, and its check is `finch vm status`; on
// Linux it runs without one, has no vm command, and keeps its version query
// (Decisions 1, 2). It is never a fallback taken when one query fails.
// Tests set it, to check both on every platform.
var finchHasVM = runtime.GOOS != "linux"

// The states `finch vm status` prints. Only a stopped VM can be started;
// finch vm init creates one that does not exist, which is setup.
const (
	vmRunning     = "Running"
	vmStopped     = "Stopped"
	vmNonexistent = "Nonexistent"
)

// finchVM is what `finch vm status` said.
type finchVM struct {
	// asked is whether finch was asked; detection does not ask one that is
	// not installed or that it does not reach.
	asked bool
	// state is vmRunning, vmStopped or vmNonexistent; "" when the query
	// failed, timed out or printed anything else.
	state string
	// said is the first line finch printed, its stdout's or else its
	// stderr's, for the error.
	said string
	// timedOut is a query that did not end within its timeout, waited: no
	// state, and not a VM known to be down.
	timedOut bool
	waited   time.Duration
}

// finchVMState asks finch for its VM's state with `finch vm status`,
// within timeout. The query never starts the VM, where finch's version
// query, v1.19.0 found, does. Its trimmed stdout, on an exit of 0, is the
// state.
func finchVMState(timeout time.Duration) finchVM {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "finch", "vm", "status")
	// As in runtimeAnswers: limactl can outlive finch and hold stdout.
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	vm := finchVM{asked: true, said: firstLine(out)}
	if vm.said == "" {
		vm.said = firstLine(stderr.Bytes())
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		vm.timedOut, vm.waited = ctx.Err() != nil, timeout
		return vm
	}
	switch s := strings.TrimSpace(string(out)); s {
	case vmRunning, vmStopped, vmNonexistent:
		vm.state = s
	}
	return vm
}

// finchVMProblem words what is wrong with finch's VM as vm says, to follow
// "is installed but", and its fix (Decision 5). offWhere is where
// start_finch_vm is false, as startFinchVM words it, when a command read it
// and it is; "" otherwise.
func finchVMProblem(vm finchVM, offWhere string) (what, fix string) {
	switch vm.state {
	case vmStopped:
		fix = "start its VM: finch vm start"
		if offWhere != "" {
			fix += "; a build starts it itself when [driver.container] " +
				"start_finch_vm is true, and it is false " + offWhere
		}
		return "its VM is not running (`finch vm status`: Stopped)", fix
	case vmNonexistent:
		return "has no VM (`finch vm status`: Nonexistent)", "create it: finch vm init"
	}
	return "`finch vm status` failed: " + vmSaid(vm), "check finch: finch vm status"
}

// vmStateWord words what finch's status query gave: its state, else as
// vmSaid does.
func vmStateWord(vm finchVM) string {
	if vm.state != "" {
		return vm.state
	}
	return vmSaid(vm)
}

// vmSaid words what finch's status query gave that is not a state: no
// answer in time, or its first line, quoted, as it may hold anything.
func vmSaid(vm finchVM) string {
	if vm.timedOut {
		return "no answer within " + seconds(vm.waited)
	}
	return strconv.Quote(vm.said)
}

// finchVMError is the error for a finch whose VM is not running, as vm
// says, for a build and for detection.
func finchVMError(vm finchVM, offWhere string) error {
	what, fix := finchVMProblem(vm, offWhere)
	return driver.Fixable(fix, "container runtime finch is installed but %s", what)
}

// namedFinchVMError is doctor's error for the finch that source names,
// whose VM is not running as vm says: where it was named, and how to name
// another there, as for any named runtime (namedRuntimeFix).
func namedFinchVMError(source string, vm finchVM, offWhere string) error {
	what, fix := finchVMProblem(vm, offWhere)
	setting, other := namedRuntimeFix(source)
	return driver.Fixable(fix+", "+other,
		"%s names the container runtime finch, which is installed but %s",
		setting, what)
}

// finchVMDidNotStart is the error for a `finch vm start` that failed, how
// saying how: its exit status, or the state finch gave after it.
func finchVMDidNotStart(how string) error {
	return driver.Fixable("start it by hand and see finch's error: finch vm start",
		"container runtime finch's VM did not start (`finch vm start`%s)", how)
}

// firstLine is the first line of b that is not blank, trimmed.
func firstLine(b []byte) string {
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// notAnswering is the error for the runtime name, installed as installed
// says, whose version query failed.
func notAnswering(name, installed string) error {
	return driver.Fixable(runtimeStartHint(name),
		"container runtime %s is installed but not running (`%s` failed)",
		installed, checkCommand(name))
}

// runtimeStartHint is the command that starts a stopped runtime.
func runtimeStartHint(name string) string {
	switch name {
	case "finch":
		return "start its VM: finch vm start (or finch vm init the first time)"
	case "podman":
		return "start its machine: podman machine start " +
			"(or podman machine init the first time)"
	default:
		return "start Docker (Docker Desktop, or the docker service)"
	}
}

// checkRelayImage refuses a relay image that is not shaped like an image
// reference. The value goes to `<runtime> pull` and to the container's
// creation as one argument, so one that starts with "-" would be read as an
// option, and a space or a control character has no place in a reference.
// A control character here is any that does not print: the C0 and C1
// controls, and the format characters (a right-to-left override, a
// zero-width space, a byte order mark) that reorder or hide the text around
// them where the value is printed; a byte that is not valid UTF-8 too.
// Empty and "dev" are the release's image and a development build; nothing
// more of a reference is checked here, which the runtime's own error does.
func checkRelayImage(img, source string) error {
	if img == "" || img == "dev" {
		return nil
	}
	bad := strings.HasPrefix(img, "-") || strings.IndexFunc(img, func(r rune) bool {
		return r == ' ' || r == utf8.RuneError || !unicode.IsPrint(r)
	}) >= 0
	if !bad {
		return nil
	}
	return driver.Fixable("set it to an image reference such as "+
		"ghcr.io/buildwarden/relay:v0.2.0 or to \"dev\", or remove it",
		"%s is %q: not an image reference", keyInFile(source), img)
}
