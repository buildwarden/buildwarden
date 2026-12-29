package drivers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/console"
)

// A driver's run (specs/driver-contract/v1.md, The build): its messages over the pipes
// of the process, and the probe that comes before it.

// Peer is a driver binary's run, over its pipes: the build sequence's
// runPeer for the exec transport.
type Peer struct {
	d   *Exec
	rec Record
	// stateFile is the build's state file, for a reap.
	stateFile string
	ev        chan RunEvent

	stopOnce sync.Once
	stopCh   chan stopMessage
	kills    chan struct{}

	// leftovers is set once the driver had to be killed and its reap did not
	// remove what the build left: its record and lock stay.
	mu        sync.Mutex
	leftovers bool
}

// NewPeer is a run of d for the build rec records, whose state the driver keeps in stateFile.
func NewPeer(d *Exec, rec Record, stateFile string) *Peer {
	return &Peer{d: d, rec: rec, stateFile: stateFile, ev: make(chan RunEvent),
		stopCh: make(chan stopMessage, 1), kills: make(chan struct{}, 8)}
}

// Begin starts the driver with the message start.
func (p *Peer) Begin(start *driver.Start) { go p.loop(start) }

// Events are the run's messages, ended by EvEnd.
func (p *Peer) Events() <-chan RunEvent { return p.ev }

// Stop asks the driver to tear down, once, and says why.
func (p *Peer) Stop(reason, detail string) {
	p.stopOnce.Do(func() {
		p.stopCh <- stopMessage{Type: "stop", Reason: reason, Detail: detail}
	})
}

// Kill is a further signal: it kills the driver's process group, or the reap
// that followed (DRV-52).
func (p *Peer) Kill() {
	select {
	case p.kills <- struct{}{}:
	default:
	}
}

// HasLeftovers reports whether the build's record and lock must stay.
func (p *Peer) HasLeftovers() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.leftovers
}

// eventKind is what a RunEvent reports.
type eventKind int

// The events of a driver's run, its messages in the specification's terms.
const (
	EvRelayStarted eventKind = iota // relay-started
	EvStarted                       // environment-started
	EvExited                        // exited
	EvEnd                           // stopped or failed: the driver tore down
)

// RunEvent is one message from the driver's run.
type RunEvent struct {
	Kind  eventKind
	Relay driver.RelayStarted
	// Reply answers relay-started: nil once warden has claimed the relay
	// (claimed), or why it was not.
	Reply  chan<- error
	Which  driver.ExitedPart
	Detail string
	// Kept and err end the run: err nil is stopped, else failed.
	Kept []string
	Err  error
}

// maxMessage is the longest message line of run (DRV-39).
const maxMessage = 1 << 20

// startMessage is start as it is written.
type startMessage struct {
	Type string `json:"type"`
	*driver.Start
}

// stopMessage is stop as it is written.
type stopMessage struct {
	Type   string `json:"type"`
	Reason string `json:"reason"`
	Detail string `json:"detail"`
}

// inMessage is a message from the driver, the fields of every type.
type inMessage struct {
	Type        string               `json:"type"`
	Claim       driver.ClaimEndpoint `json:"claim"`
	ClaimValues driver.ClaimValues   `json:"claim_values"`
	GuestOS     string               `json:"guest_os"`
	OldRelayFix string               `json:"old_relay_fix"`
	Which       string               `json:"which"`
	Detail      string               `json:"detail"`
	Kept        []string             `json:"kept"`
	Error       json.RawMessage      `json:"error"`
}

// runPipes is a driver's run process and its pipes.
type runPipes struct {
	cmd    *exec.Cmd
	exited chan struct{}
	lines  chan []byte
	bad    chan string
	tail   *tailWriter
	wmu    sync.Mutex
	stdin  io.WriteCloser
}

// write sends one message to the driver; a failed write is the driver's end,
// which the loop sees.
func (r *runPipes) write(v any) {
	data, _ := json.Marshal(v)
	r.wmu.Lock()
	defer r.wmu.Unlock()
	_, _ = r.stdin.Write(append(data, '\n'))
}

func (r *runPipes) closeInput() {
	r.wmu.Lock()
	defer r.wmu.Unlock()
	_ = r.stdin.Close()
}

// startRun starts the driver's run in its own process group, with its
// message lines read as they come.
func (p *Peer) startRun() (*runPipes, error) {
	d := p.d
	r := &runPipes{cmd: exec.Command(d.Found.Path, "run"), exited: make(chan struct{}),
		lines: make(chan []byte), bad: make(chan string, 1),
		tail: &tailWriter{max: stderrTail}}
	ownGroup(r.cmd)
	var err error
	if r.stdin, err = r.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	stdout, err := r.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	r.cmd.Stderr = io.MultiWriter(d.errOut(), r.tail)
	if err := r.cmd.Start(); err != nil {
		return nil, fmt.Errorf("running driver %s: %w", describedName(d.Found), err)
	}
	go func() {
		defer close(r.lines)
		br := bufio.NewReaderSize(stdout, 64<<10)
		for {
			line, err := readMessage(br)
			if err != nil {
				if !errors.Is(err, io.EOF) {
					r.bad <- err.Error()
				}
				return
			}
			r.lines <- line
		}
	}()
	go func() { _ = r.cmd.Wait(); close(r.exited) }()
	return r, nil
}

// loop runs the driver's run and turns its messages into events, until its
// last. A driver that breaks the dialogue is killed, and its build reaped.
func (p *Peer) loop(start *driver.Start) {
	r, err := p.startRun()
	if err != nil {
		p.ev <- RunEvent{Kind: EvEnd, Err: err}
		return
	}
	r.write(startMessage{Type: "start", Start: start})
	end := p.dialogue(r)
	// stopped or failed: the driver tore down; it exits next.
	r.closeInput()
	select {
	case <-r.exited:
	case <-p.d.after(p.d.teardown):
		killGroup(r.cmd)
		<-r.exited
	case <-p.kills:
		killGroup(r.cmd)
		<-r.exited
	}
	p.ev <- *end
}

// dialogue reads the driver's messages, sends stop when asked, and bounds
// the teardown, until the run's end.
func (p *Peer) dialogue(r *runPipes) *RunEvent {
	var timer <-chan time.Time
	stopCh, lines := p.stopCh, r.lines
	var end *RunEvent
	for end == nil {
		select {
		case line, ok := <-lines:
			if !ok {
				lines = nil
				continue
			}
			end = p.onLine(r, line)
		case what := <-r.bad:
			end = p.reapEnd(r, "wrote "+what)
		case <-r.exited:
			for lines != nil && end == nil { // what it wrote before it ended
				line, ok := <-lines
				if !ok {
					break
				}
				end = p.onLine(r, line)
			}
			if end == nil {
				end = p.reapEnd(r, "ended with neither stopped nor failed")
			}
		case m := <-stopCh:
			stopCh = nil
			r.write(m)
			r.closeInput()
			timer = p.d.after(p.d.teardown)
		case <-timer:
			what := fmt.Sprintf("did not stop within the teardown wait (%s)",
				p.d.teardown)
			end = p.reapEnd(r, what)
		case <-p.kills:
			end = p.reapEnd(r, "was killed on a second signal")
			end.Err = killedError{end.Err}
		}
	}
	return end
}

// onLine handles one message line; it returns the run's end for stopped,
// failed or a line that is not a message, after which the driver is killed
// and its build reaped.
func (p *Peer) onLine(r *runPipes, line []byte) *RunEvent {
	var m inMessage
	var obj map[string]json.RawMessage
	if json.Unmarshal(line, &obj) != nil || obj == nil || json.Unmarshal(line, &m) != nil {
		return p.reapEnd(r, "wrote a line on run's output that is not a JSON object")
	}
	switch m.Type {
	case "relay-started":
		reply := make(chan error, 1)
		p.ev <- RunEvent{Kind: EvRelayStarted, Reply: reply, Relay: driver.RelayStarted{
			Claim: m.Claim, ClaimValues: m.ClaimValues, GuestOS: m.GuestOS,
			OldRelayFix: m.OldRelayFix}}
		go func() {
			if <-reply == nil {
				r.write(map[string]string{"type": "claimed"})
			}
		}()
	case "environment-started":
		p.ev <- RunEvent{Kind: EvStarted}
	case "exited":
		p.ev <- RunEvent{Kind: EvExited, Which: driver.ExitedPart(m.Which),
			Detail: m.Detail}
	case "stopped":
		return &RunEvent{Kind: EvEnd, Kept: m.Kept}
	case "failed":
		return &RunEvent{Kind: EvEnd, Err: p.d.errorFrom(m.Error, 1, r.tail.String())}
	}
	return nil
}

// readMessage reads one message line of at most maxMessage bytes.
func readMessage(r *bufio.Reader) ([]byte, error) {
	var buf bytes.Buffer
	for {
		part, err := r.ReadSlice('\n')
		buf.Write(part)
		if buf.Len() > maxMessage+1 {
			return nil, errors.New("a message longer than 1 MiB")
		}
		switch {
		case err == nil:
			return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && buf.Len() > 0:
			return buf.Bytes(), nil
		default:
			return nil, err
		}
	}
}

// reapEnd is the end of a run whose driver had to be killed.
func (p *Peer) reapEnd(r *runPipes, what string) *RunEvent {
	return &RunEvent{Kind: EvEnd, Err: p.killAndReap(r, what)}
}

// killAndReap kills the driver's process group, then runs reap on the build
// with the record's values, bounded by the teardown wait and by a further
// signal (DRV-52, DRV-54). It returns the driver's defect; when the reap did
// not succeed, the build's leftovers stay for warden clean.
func (p *Peer) killAndReap(r *runPipes, what string) error {
	killGroup(r.cmd)
	<-r.exited
	defect := p.d.Defect(what, r.tail.String())
	if p.rec.ID == "" {
		return defect
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-p.kills:
			cancel()
		case <-ctx.Done():
		}
	}()
	_, err := p.d.Call("reap", reapRequest(p.rec, p.stateFile, p.d.Contract),
		CallOptions{Argv: []string{p.rec.ID}, Limit: p.d.teardown, Ctx: ctx})
	if err != nil {
		p.mu.Lock()
		p.leftovers = true
		p.mu.Unlock()
		console.Log.Info(
			fmt.Sprintf("the build's leftovers remain for `warden clean`: reap: %v",
				err),
		)
	}
	return defect
}

// killedError is the defect of a driver killed on a second signal, which is
// the user's choice and not the driver's fault: the build reports its
// interruption, and this is said beside it.
type killedError struct{ err error }

func (e killedError) Error() string { return e.err.Error() }

func (e killedError) Unwrap() error { return e.err }

// reapRequest is reap's request for the build rec records (DRV-60).
func reapRequest(rec Record, stateFile string, contract int) map[string]any {
	req := map[string]any{"contract": contract, "build_id": rec.ID, "tmpdir": rec.TempDir,
		"args": NonNil(rec.Args), "state_file": stateFile}
	if rec.ConfigFile != "" {
		req["config_file"] = rec.ConfigFile
	}
	return req
}

// ProbeRun probes a driver binary's run with the start message start, which
// has Probe set (DRV-30, DRV-32, DRV-33): one message, stopped or failed,
// within 30 s.
func (d *Exec) ProbeRun(start *driver.Start) error {
	line, err := json.Marshal(startMessage{Type: "start", Start: start})
	if err != nil {
		return err
	}
	cmd := exec.Command(d.Found.Path, "run")
	cmd.Stdin = bytes.NewReader(append(line, '\n'))
	var stdout bytes.Buffer
	tail := &tailWriter{max: stderrTail}
	cmd.Stdout, cmd.Stderr = &stdout, io.MultiWriter(d.errOut(), tail)
	code, err := runLimited(context.Background(), cmd, ProbeLimit, d.after)
	switch {
	case errors.Is(err, errLimit):
		return d.Defect("did not answer the probe of run within 30s", tail.String())
	case err != nil:
		return fmt.Errorf("running driver %s: %w", describedName(d.Found), err)
	}
	lines := bytes.Split(bytes.TrimSpace(stdout.Bytes()), []byte("\n"))
	var m struct {
		Type  string          `json:"type"`
		Error json.RawMessage `json:"error"`
	}
	if len(lines) != 1 || json.Unmarshal(lines[0], &m) != nil {
		return d.Defect("did not answer the probe of run with one message", tail.String())
	}
	switch {
	case m.Type == "stopped" && code == 0:
		return nil
	case m.Type == "failed" && code >= 1 && code <= 4:
		return d.errorFrom(m.Error, code, tail.String())
	}
	return d.Defect(fmt.Sprintf("answered the probe of run with %q and exit code %d",
		m.Type, code), tail.String())
}
