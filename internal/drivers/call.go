package drivers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/console"
)

// The exec transport (specs/driver-contract/v1.md, Commands): warden runs a
// driver binary's commands as processes. describe and run own the driver's
// standard output; every other command inherits the terminal and writes its
// result to the file WARDEN_DRIVER_RESULT names. The request is on standard
// input, or for attach and ext in the file WARDEN_DRIVER_REQUEST names.

// The fixed limits of the contract: describe answers within 10 s and a probe
// within 30 s (DRV-31, DRV-36).
const (
	describeLimit = 10 * time.Second
	ProbeLimit    = 30 * time.Second
)

// The environment variables that name the request and result files.
const (
	envDriverRequest = "WARDEN_DRIVER_REQUEST"
	envDriverResult  = "WARDEN_DRIVER_RESULT"
)

// stderrTail is how much of a driver's standard error warden keeps for an
// error report.
const stderrTail = 4 << 10

// clock is when a limit passes; tests replace it.
type clock func(time.Duration) <-chan time.Time

// Exec is a driver binary warden runs, once described.
type Exec struct {
	Found    *Found
	Desc     *Description
	Contract int
	after    clock
	// teardown is the teardown wait ([build] teardown_timeout).
	teardown time.Duration
	// The terminal a command inherits; nil is the process's own.
	stdin          io.Reader
	stdout, stderr io.Writer
}

func (d *Exec) out() io.Writer {
	if d.stdout == nil {
		return os.Stdout
	}
	return d.stdout
}

func (d *Exec) errOut() io.Writer {
	if d.stderr == nil {
		return os.Stderr
	}
	return d.stderr
}

func (d *Exec) in() io.Reader {
	if d.stdin == nil {
		return os.Stdin
	}
	return d.stdin
}

// errLimit is a process that did not end within its limit, and was killed.
var errLimit = errors.New("did not answer within its limit")

// runLimited runs cmd to its end and returns its exit code. With a limit, a
// process still running when it passes is killed and errLimit returned; one
// still running when ctx ends is killed and ctx's error returned.
func runLimited(ctx context.Context, cmd *exec.Cmd, limit time.Duration,
	after clock) (int, error) {
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	done := make(chan struct{})
	var waitErr error
	go func() { waitErr = cmd.Wait(); close(done) }()
	var timer <-chan time.Time
	if limit > 0 {
		timer = after(limit)
	}
	select {
	case <-done:
	case <-timer:
		killGroup(cmd)
		<-done
		return 0, errLimit
	case <-ctx.Done():
		killGroup(cmd)
		<-done
		return 0, ctx.Err()
	}
	err := waitErr
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	if err != nil {
		return 0, err
	}
	return 0, nil
}

// CallOptions are the parts of one command's call that differ.
type CallOptions struct {
	// Argv are the arguments after the command name.
	Argv []string
	// Limit bounds the command, 0 none; the teardown wait bounds a reap at
	// the end of a build, and ProbeLimit a probe.
	Limit time.Duration
	// Ctx ends the command early, as a further signal ends a reap.
	Ctx context.Context
	// OwnGroup starts the command in a process group of its own, so that the
	// terminal's Ctrl-C reaches warden only, and ctx ends all the command
	// started.
	OwnGroup bool
}

// Call runs one command other than describe and run, with req as its
// request, and returns its result object. An exit code of 1 to 4 is the
// error its result holds; anything else is a defect of the driver (DRV-21,
// DRV-22, DRV-65).
func (d *Exec) Call(command string, req any, o CallOptions) (map[string]json.RawMessage,
	error) {
	if o.Ctx == nil {
		o.Ctx = context.Background()
	}
	dir, err := os.MkdirTemp("", "warden-call-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cmd, tail, err := d.command(command, req, o.Argv, dir)
	if err != nil {
		return nil, err
	}
	if o.OwnGroup {
		ownGroup(cmd)
	}
	code, err := runLimited(o.Ctx, cmd, o.Limit, d.after)
	switch {
	case errors.Is(err, errLimit):
		return nil, d.Defect(fmt.Sprintf("did not finish %s within %s", command, o.Limit),
			tail.String())
	case err != nil:
		return nil, fmt.Errorf("running driver %s: %w", describedName(d.Found), err)
	case command == "ext" && code != 0:
		return nil, console.ExitStatusError(code)
	case command == "ext":
		return map[string]json.RawMessage{}, nil
	}
	return d.result(command, code, filepath.Join(dir, "result.json"), tail.String())
}

// command is the process of one command, with its request written where the
// command reads it, in dir, and the tail of its standard error.
func (d *Exec) command(command string, req any, argv []string,
	dir string) (*exec.Cmd, *tailWriter, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.Command(d.Found.Path, append([]string{command}, argv...)...)
	tail := &tailWriter{max: stderrTail}
	if command == "attach" || command == "ext" {
		reqFile := filepath.Join(dir, "request.json")
		if err := os.WriteFile(reqFile, data, 0o600); err != nil {
			return nil, nil, err
		}
		cmd.Env = append(cmd.Environ(), envDriverRequest+"="+reqFile)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = d.in(), d.out(), d.errOut()
	} else {
		cmd.Stdin = bytes.NewReader(data)
		cmd.Stdout, cmd.Stderr = d.out(), io.MultiWriter(d.errOut(), tail)
	}
	if command != "ext" {
		cmd.Env = append(cmd.Environ(),
			envDriverResult+"="+filepath.Join(dir, "result.json"))
	}
	return cmd, tail, nil
}

// result is what a command that exited with code left in its result file:
// its result, or the error it holds, or the driver's defect.
func (d *Exec) result(command string, code int, path,
	tail string) (map[string]json.RawMessage, error) {
	res, rerr := readResult(path)
	hasErr := rerr == nil && res["error"] != nil
	switch {
	case command == "attach" && rerr == nil && !hasErr:
		res["exit_code"], _ = json.Marshal(code)
		return res, nil
	case hasErr && command == "attach":
		return nil, d.errorFrom(res["error"], code, tail)
	case code == 0 && rerr == nil:
		return res, nil
	case code < 0 || code > 4 && command != "attach":
		return nil, d.Defect(fmt.Sprintf("exited %d from %s, a code the contract does "+
			"not have", code, command), tail)
	case hasErr && code != 0:
		return nil, d.errorFrom(res["error"], code, tail)
	case rerr != nil:
		return nil, d.Defect(fmt.Sprintf("exited %d from %s, and its result %v",
			code, command, rerr), tail)
	}
	return nil, d.Defect(fmt.Sprintf("exited %d from %s with no error in its result",
		code, command), tail)
}

// readResult reads a result file, which must hold one JSON object.
func readResult(path string) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("is missing")
	}
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(data, &m) != nil || m == nil {
		return nil, errors.New("is not one JSON object")
	}
	return m, nil
}

// errorObject is the contract's error object.
type errorObject struct {
	Code    string         `json:"code"`
	Msg     string         `json:"msg"`
	Fix     string         `json:"fix"`
	Details map[string]any `json:"details"`
}

// errorFrom maps a driver's error object to warden's error (DRV-66).
func (d *Exec) errorFrom(raw json.RawMessage, code int, tail string) error {
	var e errorObject
	if json.Unmarshal(raw, &e) != nil || e.Code == "" {
		return d.Defect(fmt.Sprintf("exited %d with an error that is not an error object",
			code), tail)
	}
	return d.mapError(e, tail)
}

func (d *Exec) mapError(e errorObject, tail string) error {
	switch e.Code {
	case "fixable":
		return driver.Fixable(e.Fix, "%s", e.Msg)
	case "busy":
		return &Error{driverName: d.Found.Name, msg: e.Msg}
	case "unsupported-contract":
		return driver.Fixable("update the driver, or warden, so they share a contract "+
			"version", "driver %s: %s (warden speaks contract %d)",
			describedName(d.Found), e.Msg, d.Contract)
	case "invalid-request", "unsupported-command":
		return d.Defect(fmt.Sprintf("refused warden's request (%s): %s", e.Code, e.Msg),
			tail)
	}
	err := d.Defect(e.Msg, tail)
	err.internal = true
	return err
}

// Defect is a defect of this driver, reported with its own bug link.
func (d *Exec) Defect(what, tail string) *Error {
	return defectOf(describedName(d.Found), d.Desc, what, tail)
}

// Error is a failure a driver reported, or a defect of the driver
// (DRV-67): main prints it with the tail of the driver's standard error and
// the driver's bug link, not warden's.
type Error struct {
	driverName string
	msg        string
	// Bug is true for a defect or an internal error: the driver's bug text
	// follows, naming its version and bug_url.
	Bug      bool
	internal bool
	version  string
	bugURL   string
	tail     string
}

func (e *Error) Error() string {
	if e.internal || !e.Bug {
		return fmt.Sprintf("driver %s: %s", e.driverName, e.msg)
	}
	return fmt.Sprintf("driver defect: the driver %s %s", e.driverName, e.msg)
}

func defectOf(who string, desc *Description, what, tail string) *Error {
	e := &Error{driverName: who, msg: what, Bug: true, tail: tail}
	if desc != nil {
		e.version, e.bugURL = desc.Version, desc.BugURL
	}
	return e
}

// Report prints the error as main does for a driver's error.
func (e *Error) Report() {
	console.Log.Error(e.Error())
	if t := strings.TrimSpace(e.tail); t != "" {
		fmt.Fprintf(console.Log.Out, "  The driver's last output:\n")
		for _, l := range strings.Split(t, "\n") {
			fmt.Fprintf(console.Log.Out, "    %s\n", driver.EscapeOutside(l))
		}
	}
	if !e.Bug {
		return
	}
	who := e.driverName
	if e.version != "" {
		who += " version " + e.version
	}
	where := "to whoever provides it"
	if e.bugURL != "" {
		where = "at " + driver.EscapeOutside(e.bugURL)
	}
	fmt.Fprintf(console.Log.Out, "\n  This is a bug in the driver %s; report it %s\n\n",
		driver.EscapeOutside(who), where)
}

// tailWriter keeps the last max bytes written to it.
type tailWriter struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tailWriter) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// CheckUTF8Paths refuses, before a driver binary starts, a path a request
// would carry that is not valid UTF-8, which JSON cannot carry unchanged
// (DRV-19).
func CheckUTF8Paths(paths map[string]string) error {
	for _, what := range []string{"context", "output", "temporary"} {
		p := paths[what]
		if p != "" && !utf8.ValidString(p) {
			return driver.Fixable("rename it, or choose another directory whose "+
				"path is valid UTF-8", "the %s directory %s is not a valid UTF-8 "+
				"path, which a driver binary cannot be sent", what,
				driver.EscapeOutside(p))
		}
	}
	return nil
}

// NonNil is s, or an empty list for none, which JSON writes as [].
func NonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// WithConfig adds config_file to a request when there is a config file
// (DRV-62).
func WithConfig(req map[string]any, configFile string) map[string]any {
	if configFile != "" {
		req["config_file"] = configFile
	}
	return req
}

// ResultInt reads an integer field of a result.
func ResultInt(res map[string]json.RawMessage, field string) int {
	var n int
	_ = json.Unmarshal(res[field], &n)
	return n
}
