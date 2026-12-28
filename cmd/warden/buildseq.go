package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// The build sequence (specs/driver-contract/v1.md, The build): one piece of
// code over either transport. warden sends start, claims the relay at the
// endpoint the driver reports, sends claimed, waits for the build through
// the collector, sends stop, and waits for the driver to tear down. The
// driver's side is a runPeer: a linked driver's Run called in warden's
// process, or a driver binary's run over its pipes.

// buildExitGrace is how long a build whose environment exited is given to
// deliver a completion already on its way, before it is failed (DRV-48), and a
// driver whose relay's connection ended to say why (DRV-54).
const buildExitGrace = 10 * time.Second

// eventKind is what a runEvent reports.
type eventKind int

// The events of a driver's run, its messages in the specification's terms.
const (
	evRelayStarted eventKind = iota // relay-started
	evStarted                       // environment-started
	evExited                        // exited
	evEnd                           // stopped or failed: the driver tore down
)

// runEvent is one message from the driver's run.
type runEvent struct {
	kind  eventKind
	relay driver.RelayStarted
	// reply answers relay-started: nil once warden has claimed the relay
	// (claimed), or why it was not.
	reply  chan<- error
	which  driver.ExitedPart
	detail string
	// kept and err end the run: err nil is stopped, else failed.
	kept []string
	err  error
}

// runPeer is the driver's side of a build sequence.
type runPeer interface {
	// begin starts the driver's run with start; its messages arrive on
	// events, the last of them evEnd.
	begin(start *driver.Start)
	events() <-chan runEvent
	// stop asks the driver to tear down, once; later calls do nothing.
	stop(reason, detail string)
}

// buildSession is the collector's side of a build: driver.Session, which
// tests replace.
type buildSession interface {
	// claim starts the collector for the guest r reports and claims the
	// relay at r's endpoint, until the relay is ready.
	claim(ctx context.Context, r driver.RelayStarted) error
	// wait returns when the build completes (nil, or a *driver.ExitError),
	// fails, or ctx ends.
	wait(ctx context.Context) error
	// result is the build's result when the collector holds its completion:
	// nil or a *driver.ExitError, and true.
	result() (error, bool)
	// close ends the session; the collector's files are complete after it.
	close()
}

// buildOutcome is how a build ended.
type buildOutcome struct {
	// err is nil for a build that completed with code 0, a *driver.ExitError
	// for one that completed with another code, and otherwise why it failed.
	err error
	// interrupted, terminated and timedOut name why warden stopped it:
	// SIGINT, SIGTERM or --timeout.
	interrupted, terminated, timedOut bool
	// claimed reports that a claim was made, so the session holds output.
	claimed bool
	// kept is what the driver left under --keep-vms.
	kept []string
	// teardownErr is an error the driver reported after it was asked to
	// stop: the build's result stands, and this is said beside it.
	teardownErr error
	// shellCode is the shell's exit code, for a shell whose attach ran.
	shellCode int
	// leftovers is set when a driver binary had to be killed and its reap
	// did not remove what the build left: the record and lock stay.
	leftovers bool
}

// killer is a runPeer that a further signal can kill: a driver binary, whose
// process group is killed and its build reaped (DRV-52).
type killer interface{ kill() }

// attachResult is how an attach ended: the shell's exit code, or the
// attach's own failure.
type attachResult struct {
	code int
	err  error
}

// buildSequence runs one build of a driver.
type buildSequence struct {
	start   *driver.Start
	peer    runPeer
	session buildSession
	// timeout is --timeout, counted from start; zero is none.
	timeout time.Duration
	// signals delivers SIGINT and SIGTERM. stopSignals is called on the
	// first, so that a second one ends warden at once.
	signals     <-chan os.Signal
	stopSignals func()
	// after is the clock of the grace and the timeout.
	after func(time.Duration) <-chan time.Time
	// attach, for a start in mode shell, enters the held environment once it
	// is reported started, and returns the shell's exit code. The sequence
	// then waits for no completion: the shell's exit ends it.
	attach func() (int, error)
}

// errStopped is what a claim the sequence gave up on returns to the driver.
var errStopped = errors.New("the build was stopped")

// seqState is a running sequence's state.
type seqState struct {
	*buildSequence
	out     buildOutcome
	decided bool // out.err is set
	stopped bool // stop was sent
	relayUp bool // relay-started was received
	claimed bool // claimed was sent

	pending     chan<- error // the reply to a relay-started being claimed
	cancelClaim context.CancelFunc
	cancelWait  context.CancelFunc
	claimDone   chan error
	waitDone    chan error
	attachDone  chan attachResult
	grace       <-chan time.Time
	envExited   bool // the environment exited, for the reason graceDetail
	graceDetail string
	relayLost   error  // the relay's connection ended; the grace is for the driver
	relayGone   string // why a claim in progress was cancelled
}

// decide sets the outcome, the first cause winning, and sends stop.
func (st *seqState) decide(err error, reason string) {
	if !st.decided {
		st.out.err, st.decided = err, true
	}
	if st.stopped {
		return
	}
	st.stopped = true
	detail := "the build completed"
	switch {
	case err != nil:
		detail = err.Error()
	case reason == driver.StopShellExited:
		detail = "the shell exited"
	}
	st.cancelClaim()
	st.cancelWait()
	st.peer.stop(reason, detail)
}

// run runs the sequence to its end: until the driver has torn down.
func (s *buildSequence) run() buildOutcome {
	st := &seqState{buildSequence: s, cancelClaim: func() {}, cancelWait: func() {},
		claimDone: make(chan error, 1), waitDone: make(chan error, 1),
		attachDone: make(chan attachResult, 1)}
	defer func() { st.cancelClaim(); st.cancelWait() }()
	var deadline <-chan time.Time
	if s.timeout > 0 {
		deadline = s.after(s.timeout)
	}
	s.peer.begin(s.start)
	for {
		select {
		case ev := <-s.peer.events():
			if st.onEvent(ev) {
				if l, ok := s.peer.(interface{ hasLeftovers() bool }); ok {
					st.out.leftovers = l.hasLeftovers()
				}
				return st.out
			}
		case err := <-st.claimDone:
			st.onClaimed(err)
		case err := <-st.waitDone:
			st.onWaited(err)
		case r := <-st.attachDone:
			st.out.shellCode = r.code
			st.decide(r.err, driver.StopShellExited)
		case <-st.grace:
			st.decide(st.graceError(), driver.StopFailed)
		case sig := <-s.signals:
			st.onSignal(sig)
		case <-deadline:
			if !st.stopped {
				st.out.timedOut = true
				st.decide(context.DeadlineExceeded, driver.StopTimeout)
			}
		}
	}
}

// onWaited ends the build with what waiting for it gave. The end of the relay's
// connection alone is not yet why the build failed: a driver that cannot go on
// stops its relay first and sends its error last, so it gets the grace.
func (st *seqState) onWaited(err error) {
	var ee *driver.ExitError
	switch {
	case errors.Is(err, driver.ErrRelayLost) && !st.stopped:
		st.relayLost = err
		if st.grace == nil {
			st.grace = st.after(buildExitGrace)
		}
	case err != nil && !errors.As(err, &ee):
		st.decide(err, driver.StopFailed)
	default:
		st.decide(err, driver.StopCompleted)
	}
}

// graceError is the build's failure once the grace has passed: the exit of the
// environment, where the driver reported it, says more than the lost relay.
func (st *seqState) graceError() error {
	if st.envExited {
		return st.exitedError()
	}
	return st.relayLost
}

// exitedError is the build's failure when the environment exited and no
// completion came within the grace: the guest's doing, not warden's, so it
// is fixable and points at what the build printed last.
func (st *seqState) exitedError() error {
	log := "build-output.log in the output directory"
	if st.start != nil && st.start.DiagnosticsDir != "" {
		log = filepath.Join(st.start.DiagnosticsDir, "build-output.log")
	}
	return driver.Fixable("see "+log+" for the last thing the build printed",
		"the build environment exited before the build completed: %s", st.graceDetail)
}

// onEvent handles one message of the driver's, and reports whether it was
// the last.
func (st *seqState) onEvent(ev runEvent) bool {
	switch ev.kind {
	case evRelayStarted:
		st.onRelayStarted(ev)
	case evStarted:
		switch {
		case st.stopped:
		case !st.claimed:
			st.decide(driverDefect("reported its environment started before "+
				"warden had claimed the relay"), driver.StopFailed)
		case st.attach != nil:
			go func() {
				code, err := st.attach()
				st.attachDone <- attachResult{code, err}
			}()
		}
	case evExited:
		st.onExited(ev)
	case evEnd:
		st.onEnd(ev)
		return true
	}
	return false
}

// onRelayStarted claims the relay the driver reports, in the background.
func (st *seqState) onRelayStarted(ev runEvent) {
	switch {
	case st.stopped:
		ev.reply <- errStopped
	case st.relayUp:
		ev.reply <- errStopped
		st.decide(driverDefect("reported its relay started twice"), driver.StopFailed)
	default:
		st.relayUp, st.pending, st.out.claimed = true, ev.reply, true
		var ctx context.Context
		ctx, st.cancelClaim = context.WithCancel(context.Background())
		r := ev.relay
		go func() { st.claimDone <- st.session.claim(ctx, r) }()
	}
}

// onClaimed answers the driver's relay-started with the claim's result, and
// once the relay is claimed waits for the build.
func (st *seqState) onClaimed(err error) {
	reply := st.pending
	st.pending = nil
	switch {
	case err == nil && !st.stopped:
		st.claimed = true
		if st.attach == nil { // a shell's end is its attach's, not a completion
			var ctx context.Context
			ctx, st.cancelWait = context.WithCancel(context.Background())
			go func() { st.waitDone <- st.session.wait(ctx) }()
		}
		reply <- nil
		return
	case st.relayGone != "":
		err = fmt.Errorf("the relay exited before it was claimed: %s", st.relayGone)
	case err == nil || st.stopped:
		err = errStopped
	}
	reply <- err
	st.decide(err, driver.StopFailed)
}

// onExited applies the rule of DRV-48: a relay that exited cancels the
// claim or fails the build at once; an environment that exited gives a
// completion on its way the grace.
func (st *seqState) onExited(ev runEvent) {
	switch {
	case st.stopped:
	case ev.which == driver.ExitedRelay && st.pending != nil:
		st.relayGone = ev.detail
		st.cancelClaim()
	case ev.which == driver.ExitedRelay:
		st.decide(fmt.Errorf("the relay exited: %s", ev.detail), driver.StopFailed)
	case !st.envExited:
		if _, ok := st.session.result(); ok {
			return // the completion is in; wait returns it
		}
		st.envExited, st.graceDetail = true, ev.detail
		if st.grace == nil { // else a lost relay's runs, and ends as it would
			st.grace = st.after(buildExitGrace)
		}
	}
}

// onEnd ends the sequence with the driver's last message.
func (st *seqState) onEnd(ev runEvent) {
	st.out.kept = ev.kept
	if st.pending != nil {
		st.pending <- errStopped
		st.pending = nil
	}
	switch {
	case st.stopped:
		// A driver returns the claim's refusal it was given, or says it was
		// stopped; anything else is its teardown's own failure.
		if ev.err != nil && !errors.Is(ev.err, st.out.err) &&
			!errors.Is(ev.err, errStopped) {
			st.out.teardownErr = ev.err
		}
	case ev.err != nil:
		// A driver that broke the dialogue does not undo a completion the
		// collector already holds: it is said beside the result (DRV-54).
		var de *driverError
		if errors.As(ev.err, &de) && de.bug {
			if res, ok := st.session.result(); ok {
				st.decided, st.out.err, st.stopped = true, res, true
				st.out.teardownErr = ev.err
				return
			}
		}
		st.decide(ev.err, driver.StopFailed)
	default:
		// It stopped by itself: only a completion already in makes that a
		// result.
		if res, ok := st.session.result(); ok {
			st.decided, st.out.err = true, res
			st.stopped = true
			return
		}
		st.decide(driverDefect("ended the build before warden asked it to stop"),
			driver.StopFailed)
	}
}

// onSignal stops the build on the first SIGINT or SIGTERM. A further one
// kills a driver binary, and then its reap.
func (st *seqState) onSignal(sig os.Signal) {
	if st.stopped {
		if k, ok := st.peer.(killer); ok {
			k.kill()
		}
		return
	}
	st.stopSignals()
	if sig == syscall.SIGTERM {
		st.out.terminated = true
		st.decide(errors.New("terminated (SIGTERM)"), driver.StopInterrupted)
		return
	}
	st.out.interrupted = true
	fmt.Fprintf(os.Stderr, "\nInterrupted, cleaning up... (press ctrl+c again to force)\n")
	st.decide(context.Canceled, driver.StopInterrupted)
}

// driverDefect is a driver that broke the build dialogue: a defect of the
// driver, not of the build (DRV-22).
func driverDefect(what string) error {
	return fmt.Errorf("driver defect: the driver %s", what)
}

// runSequence runs the build sequence of the driver p prepared in mode, and
// finalizes the output once a claim was made: warden makes the claim token,
// starts the collector and claims the relay, owns SIGINT and SIGTERM and
// --timeout. A shell has no --timeout, as before the build sequence.
func runSequence(p *prepared, mode string) (buildOutcome, error) {
	token, err := driver.RandomToken()
	if err != nil {
		return buildOutcome{}, err
	}
	caps := p.sd.caps()
	start := newStart(p.cfg, p.req, caps, p.id, token, p.live.statePath())
	start.Mode = mode
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)
	sess := &collectorSession{req: p.req, token: token, verbose: p.cfg.Output.Verbose,
		upstreamAllowSource: p.cfg.VM.UpstreamAllowSource,
		trailingSource:      p.cfg.Relay.TrailingSource}
	seq := &buildSequence{start: start, session: sess, timeout: p.req.Timeout,
		signals: sigs, stopSignals: func() { signal.Stop(sigs) }, after: time.After}
	if p.sd.bin != nil {
		start.Contract = p.sd.bin.contract
		seq.peer = newExecPeer(p.sd.bin, p.live.record, p.live.statePath())
		// warden keeps the signals: a second one kills the driver.
		seq.stopSignals = func() {}
	} else {
		seq.peer = newLinkedPeer(p.sd.linked, p.sd.name(), p.cfg, p.req)
	}
	if mode == driver.ModeShell {
		seq.timeout = 0
		seq.attach = func() (int, error) { return attach(p) }
	}
	out := seq.run()
	sess.close()
	if out.claimed {
		driver.FinalizeOutput(p.req.OutputDir, p.req.Compress)
	}
	return out, nil
}

// attach enters the held environment of the shell p prepared, and returns the
// shell's exit code; an error is the attach's own failure (DRV-28). A driver
// binary is sent the record's values (DRV-60).
func attach(p *prepared) (int, error) {
	if p.sd.bin == nil {
		return p.sd.linked.Attach(context.Background(), p.cfg, p.req, p.id)
	}
	rec := p.live.record
	req := withConfig(map[string]any{"contract": p.sd.bin.contract, "build_id": rec.ID,
		"args": nonNil(rec.Args), "state_file": p.live.statePath()}, rec.ConfigFile)
	res, err := p.sd.bin.call("attach", req, callOpts{argv: []string{rec.ID}})
	if err != nil {
		return 0, err
	}
	return resultInt(res, "exit_code"), nil
}

// reportShell gives warden shell's exit: the shell's own code, quietly, as
// leaving it with a non-zero status is the user's own result; 130 for
// Ctrl-C; and 1 for SIGTERM, a failed attach and every other failure
// (UX-09).
func reportShell(out buildOutcome) error {
	if out.teardownErr != nil {
		log.Info(fmt.Sprintf("warning: the driver's teardown failed: %v", out.teardownErr))
	}
	switch {
	case out.interrupted:
		fmt.Fprintln(os.Stderr, "warden: shell interrupted")
		return exitStatusError(exitInterrupted)
	case out.terminated:
		fmt.Fprintln(os.Stderr, "warden: shell terminated (SIGTERM)")
		return exitStatusError(1)
	case out.err != nil:
		return out.err
	case out.shellCode != 0:
		return exitStatusError(out.shellCode)
	}
	return nil
}

// reportBuild says how the build ended and gives warden's exit: the build
// script's code, 124 for --timeout, 130 for Ctrl-C, and 1 for SIGTERM and
// every other failure (UX-09).
func reportBuild(out buildOutcome, req *driver.BuildRequest) error {
	if out.teardownErr != nil {
		log.Info(fmt.Sprintf("warning: the driver's teardown failed: %v", out.teardownErr))
	}
	for _, k := range out.kept {
		log.Info("--keep-vms: left " + k)
	}
	var ee *driver.ExitError
	switch {
	case out.err == nil:
		fmt.Fprintf(os.Stderr, "warden: build SUCCEEDED (output: %s)\n", req.OutputDir)
		return nil
	case errors.As(out.err, &ee):
		msg := fmt.Sprintf("warden: build FAILED (exit code %d)", ee.Code)
		if ee.Detail != "" {
			msg += ": " + ee.Detail
		}
		fmt.Fprintln(os.Stderr, msg)
		return exitStatusError(ee.Code)
	case out.timedOut:
		fmt.Fprintf(os.Stderr,
			"warden: build FAILED: timed out after %s (--timeout)\n", req.Timeout)
		return exitStatusError(exitTimedOut)
	case out.interrupted:
		fmt.Fprintln(os.Stderr, "warden: build interrupted")
		return exitStatusError(exitInterrupted)
	case out.terminated:
		fmt.Fprintln(os.Stderr, "warden: build terminated (SIGTERM)")
		return exitStatusError(1)
	}
	fmt.Fprintln(os.Stderr, "warden: build FAILED")
	return out.err
}

// newStart is the start message of a build of a driver with caps: the build
// ID, claim token and state file are empty for a probe (DRV-32).
func newStart(cfg *Config, req *driver.BuildRequest, caps capabilities,
	id, token, stateFile string) *driver.Start {
	st := &driver.Start{
		Contract: contractVersion, BuildID: id, Mode: driver.ModeBuild,
		ClaimToken: token, GuestOS: req.GuestOS, Image: req.Image,
		BaseImage: req.BaseImage, BuildScript: req.BuildScript,
		ContextDir: req.ContextDir, TempDir: req.TempDir, StateFile: stateFile,
		Keep: req.KeepVMs && caps.Keep != keepNone, Verbose: cfg.Output.Verbose,
		ConfigFile: absConfigFile(cfg), Args: driverFlags.argsFor("run"),
	}
	if id != "" {
		st.DiagnosticsDir, _ = filepath.Abs(req.OutputDir)
	}
	if caps.vm() {
		st.VM = &driver.StartVM{CPUs: req.CPUs, MemoryMB: req.MemoryMB,
			BuildLink: req.BuildLink.String(), DNS: []string{}}
		if _, source, err := resolveBuildLink(cfg); err == nil {
			st.VM.BuildLinkSource = source
		}
		if req.BuildLink.IsZero() {
			st.VM.BuildLink = ""
		}
		for _, a := range req.DNS {
			st.VM.DNS = append(st.VM.DNS, a.String())
		}
	}
	return st
}

// linkedPeer runs a linked driver's Run in warden's process, its messages as
// the calls of the driver.Host it is given.
type linkedPeer struct {
	d    *linkedDriver
	name string
	cfg  *Config
	req  *driver.BuildRequest
	ev   chan runEvent

	once   sync.Once
	stopCh chan struct{}
	reason string
}

func newLinkedPeer(d *linkedDriver, name string, cfg *Config,
	req *driver.BuildRequest) *linkedPeer {
	return &linkedPeer{d: d, name: name, cfg: cfg, req: req, ev: make(chan runEvent),
		stopCh: make(chan struct{})}
}

func (p *linkedPeer) begin(start *driver.Start) {
	go func() {
		// The driver's context is not cancelled: stop is how it is told to
		// tear down, and its teardown needs a live context.
		kept, err := callLinkedRun(context.Background(), p.d, p.name, p.cfg, p.req,
			start, linkedHost{p})
		p.ev <- runEvent{kind: evEnd, kept: kept, err: err}
	}()
}

func (p *linkedPeer) events() <-chan runEvent { return p.ev }

func (p *linkedPeer) stop(reason, _ string) {
	p.once.Do(func() {
		p.reason = reason
		close(p.stopCh)
	})
}

// linkedHost is warden's driver.Host for a linked driver.
type linkedHost struct{ p *linkedPeer }

func (h linkedHost) ClaimRelay(ctx context.Context, r driver.RelayStarted) error {
	reply := make(chan error, 1)
	select {
	case h.p.ev <- runEvent{kind: evRelayStarted, relay: r, reply: reply}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h linkedHost) Started() error {
	h.p.ev <- runEvent{kind: evStarted}
	return nil
}

func (h linkedHost) Exited(which driver.ExitedPart, detail string) {
	h.p.ev <- runEvent{kind: evExited, which: which, detail: detail}
}

func (h linkedHost) Wait(ctx context.Context) string {
	select {
	case <-h.p.stopCh:
		return h.p.reason
	case <-ctx.Done():
		return driver.StopInterrupted
	}
}

// collectorSession is the build's driver.Session: warden's collector, served
// to the relay over the tunnel warden opens on the claim connection.
type collectorSession struct {
	req     *driver.BuildRequest
	token   string
	verbose bool
	// upstreamAllowSource is the config file that set [vm] upstream_allow.
	upstreamAllowSource string
	// trailingSource is the config file that set [relay]
	// trailing_download_timeout_seconds.
	trailingSource string
	s              *driver.Session
}

func (c *collectorSession) claim(ctx context.Context, r driver.RelayStarted) error {
	if r.Claim.Network != driver.ClaimTCP {
		return driverDefect(fmt.Sprintf("reported a claim endpoint on network %q",
			r.Claim.Network))
	}
	dns, err := parseUpstreamDNS(r.ClaimValues.UpstreamDNS)
	if err != nil {
		return driverDefect(err.Error())
	}
	s, err := driver.StartSession(driver.SessionConfig{
		OutputDir:   c.req.OutputDir,
		ContextDir:  c.req.ContextDir,
		BuildScript: c.req.BuildScript,
		GuestOS:     r.GuestOS,
		OutputTee:   driver.ConsoleTee(c.req),
		Verbose:     c.verbose,
		Warn:        log.Info,
	})
	if err != nil {
		return err
	}
	c.s = s
	claimReq := *c.req
	claimReq.DNS = dns
	_, err = s.ClaimRelay(ctx, r.Claim.Address, c.token, &claimReq,
		r.ClaimValues.Environment, r.ClaimValues.BuildLink, r.OldRelayFix)
	return trailingRefused(upstreamAllowRefused(err, c.upstreamAllowSource),
		c.trailingSource)
}

func (c *collectorSession) wait(ctx context.Context) error { return c.s.Wait(ctx) }

func (c *collectorSession) result() (error, bool) {
	if c.s == nil {
		return nil, false
	}
	sig, ok := c.s.Collector.Status()
	if !ok {
		return nil, false
	}
	if sig.ExitCode == 0 {
		return nil, true
	}
	detail := sig.Error
	if detail == "" {
		detail = sig.Message
	}
	return &driver.ExitError{Code: sig.ExitCode, Detail: detail}, true
}

func (c *collectorSession) close() {
	if c.s != nil {
		c.s.Close()
	}
}

// parseUpstreamDNS reads the relay's upstream resolvers a driver reported.
func parseUpstreamDNS(ss []string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, s := range ss {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("reported an upstream resolver %q that is not an "+
				"address", s)
		}
		out = append(out, a)
	}
	return out, nil
}
