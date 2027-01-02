package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// start is the fields of the start message the fake reads.
type start struct {
	Type           string   `json:"type"`
	Contract       int      `json:"contract"`
	Probe          bool     `json:"probe"`
	BuildID        string   `json:"build_id"`
	Mode           string   `json:"mode"`
	ClaimToken     string   `json:"claim_token"`
	GuestOS        string   `json:"guest_os"`
	TempDir        string   `json:"tmpdir"`
	DiagnosticsDir string   `json:"diagnostics_dir"`
	StateFile      string   `json:"state_file"`
	Keep           bool     `json:"keep"`
	ConfigFile     string   `json:"config_file"`
	Args           []string `json:"args"`
	Image          string   `json:"image"`
	ImagePending   bool     `json:"image_pending"`
}

// out writes run's messages; a write that fails is dropped, so that the
// teardown goes on when the orchestrator is gone (DRV-51).
var out = struct {
	sync.Mutex
	w *os.File
}{w: os.Stdout}

func send(m map[string]any) {
	data, _ := json.Marshal(m)
	out.Lock()
	defer out.Unlock()
	_, _ = out.w.Write(append(data, '\n'))
}

func failed(err error) int {
	obj, exit := errorObject(err)
	fmt.Fprintln(os.Stderr, "warden-driver-fake:", err)
	send(map[string]any{"type": "failed", "error": obj})
	return exit
}

// run is the run command: the build's messages on stdin and stdout.
func run() int {
	if fault != faultDieClosedStderr {
		signal.Ignore(syscall.SIGPIPE)
	}
	if fault == faultStrayStdout {
		fmt.Println("a stray line on stdout")
	}
	in := lines(os.Stdin)
	first, ok := <-in
	if !ok {
		if fault == faultIgnoreEOF {
			for {
				time.Sleep(time.Hour)
			}
		}
		return 0
	}
	data, _ := json.Marshal(first)
	var st start
	if err := json.Unmarshal(data, &st); err != nil || st.Type != "start" {
		return failed(invalid("the first message is not start"))
	}
	if st.Contract != 1 {
		return failed(&codeError{code: "unsupported-contract", exit: 4,
			msg: fmt.Sprintf("the fake speaks contract 1, not %d", st.Contract)})
	}
	cfg, err := readConfig("run", st.ConfigFile, st.Args, st.Probe)
	if err != nil {
		return failed(err)
	}
	// The guest is checked before anything of the host (DRV-84).
	if err := checkStart(&st); err != nil {
		return failed(err)
	}
	relay, err := stubRelay()
	if err != nil {
		return failed(err)
	}
	if st.Probe {
		cfg.echo()
		fmt.Fprintf(os.Stderr, "fake: probe: image=%q image_pending=%v\n", st.Image,
			st.ImagePending)
		send(map[string]any{"type": "stopped"})
		return 0
	}
	return build(&st, cfg, relay, in)
}

// checkStart checks what start asks for: its guest, and that an image to come
// is a probe's and has no image beside it (DRV-91).
func checkStart(st *start) error {
	if err := checkGuest(st); err != nil {
		return err
	}
	if st.ImagePending && (!st.Probe || st.Image != "" || fault == faultImagePending) {
		return invalid("image_pending is set in a build, or beside an image")
	}
	return nil
}

// stubRelay is the stubrelay program beside the fake.
func stubRelay() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	name := "stubrelay"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(filepath.Dir(self), name)
	if _, err := os.Stat(path); err != nil {
		return "", &fixable{msg: fmt.Sprintf("the fake's relay %s is missing", path),
			fix: "build conformance/driver/stubrelay beside warden-driver-fake"}
	}
	return path, nil
}

// build runs one build: the stub relay, then the environment, which is a
// line on stderr, until stop or the end of input.
func build(st *start, cfg *config, relayPath string, in <-chan map[string]any) int {
	dir := buildDir(st.TempDir, st.BuildID)
	stData, _ := json.Marshal(state{WorkDir: dir, Shell: st.Mode == "shell"})
	if err := os.WriteFile(st.StateFile, stData, 0o600); err != nil {
		return failed(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return failed(err)
	}
	relay, addr, err := startRelay(relayPath, st)
	if err != nil {
		_ = os.RemoveAll(dir)
		return failed(err)
	}
	// reap and clean stop the relay of a build whose driver was killed.
	_ = os.WriteFile(filepath.Join(dir, relayPIDFile),
		[]byte(strconv.Itoa(relay.Process.Pid)), 0o600)
	if fault == faultOrphanAlive {
		if err := startWaiter(st.BuildID, dir); err != nil {
			_ = relay.Process.Kill()
			_ = os.RemoveAll(dir)
			return failed(err)
		}
	}
	stopping := make(chan struct{})
	go func() {
		_ = relay.Wait()
		select {
		case <-stopping:
		default:
			send(map[string]any{"type": "exited", "which": "relay",
				"detail": "the stub relay exited"})
		}
	}()
	// What an earlier build left there, if the output directory is used again.
	caPath := filepath.Join(st.DiagnosticsDir, "ca.cert.pem")
	earlier, _ := os.ReadFile(caPath)
	reported := st.GuestOS
	if fault == faultReportLinux {
		reported = "linux"
	}
	send(map[string]any{"type": "relay-started",
		"claim":        map[string]any{"network": "tcp", "address": addr},
		"claim_values": map[string]any{}, "guest_os": reported,
		"old_relay_fix": "rebuild stubrelay beside warden-driver-fake"})
	stopped, broken := environment(st, cfg, in, caPath, earlier)
	for !stopped && fault == faultIgnoreEOF {
		time.Sleep(time.Hour)
	}
	close(stopping)
	if broken != nil {
		_ = relay.Process.Kill()
		_ = os.RemoveAll(dir)
		return failed(broken)
	}
	return teardown(st, relay, dir)
}

// environment starts the environment once claimed is read, and takes the messages
// until stop, which it reports, or the end of input. Its error is a claimed that
// came without this build's certificate.
func environment(st *start, cfg *config, in <-chan map[string]any, caPath string,
	earlier []byte) (stopped bool, err error) {
	for m := range in {
		switch m["type"] {
		case "claimed":
			if err := checkCertificate(caPath, earlier); err != nil {
				return false, err
			}
			g := cfg.greeting
			if cfg.shout {
				g = strings.ToUpper(g)
			}
			fmt.Fprintf(os.Stderr, "fake: %s, build %s\n", g, st.BuildID)
			if st.Image != "" {
				fmt.Fprintf(os.Stderr, "fake: image %s\n", st.Image)
			}
			send(map[string]any{"type": "environment-started"})
		case "stop":
			return true, nil
		}
	}
	return false, nil
}

// checkCertificate checks, as a driver that needs it does, that the relay's
// certificate is at path once claimed was read, and is not the one that an earlier
// build left there (DRV-92). It holds the suite and warden, which both run the
// fake, to their side of it.
func checkCertificate(path string, earlier []byte) error {
	got, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("claimed came with no relay's certificate: %w", err)
	}
	if block, _ := pem.Decode(got); block == nil || bytes.Equal(got, earlier) {
		return fmt.Errorf("claimed came with %s not this build's", path)
	}
	if fault == faultChangeCertificate {
		return os.WriteFile(path, nil, 0o600)
	}
	return nil
}

// teardown stops the relay and removes the build's work, writing its log
// whether or not anyone still reads it.
func teardown(st *start, relay *exec.Cmd, dir string) int {
	if fault == faultNoTeardown {
		send(map[string]any{"type": "stopped"})
		return 0
	}
	// The relay is killed through its own process, not relay.pid: run's
	// goroutine may have reaped it already, and its PID been reused.
	_ = relay.Process.Kill()
	killPIDFile(dir, waiterPIDFile)
	if d, err := time.ParseDuration(os.Getenv("WARDEN_FAKE_TEARDOWN")); err == nil {
		time.Sleep(d)
	}
	for i := range 20 {
		if _, err := fmt.Fprintf(os.Stderr, "fake: tearing down (%d)\n", i); err != nil &&
			fault == faultDieClosedStderr {
			os.Exit(1)
		}
	}
	msg := map[string]any{"type": "stopped"}
	if st.Keep {
		msg["kept"] = []string{dir}
	} else if err := os.RemoveAll(dir); err != nil {
		return failed(err)
	}
	send(msg)
	return 0
}

// startRelay starts the stub relay with the claim token and returns the
// address it accepts its claim on.
func startRelay(path string, st *start) (*exec.Cmd, string, error) {
	cmd := exec.Command(path, "--listen", "127.0.0.1:0")
	cmd.Env = append(os.Environ(), "WARDEN_CLAIM_TOKEN="+st.ClaimToken)
	if st.DiagnosticsDir != "" {
		if log, err := os.Create(filepath.Join(st.DiagnosticsDir,
			"relay.log")); err == nil {
			cmd.Stderr = log
		}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err
	}
	if err := cmd.Start(); err != nil {
		return nil, "", err
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	addr, ok := strings.CutPrefix(strings.TrimSpace(line), "listening ")
	if err != nil || !ok {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, "", fmt.Errorf("the stub relay did not report its address: %q", line)
	}
	return cmd, addr, nil
}

// waiterEnv marks the fake's process as a build's waiter (faultOrphanAlive).
const waiterEnv = "WARDEN_FAKE_WAITER"

// startWaiter starts, under faultOrphanAlive, a child of the fake that names
// build id in its arguments and runs until it is killed, as the container
// driver's `container wait warden-build-<id>` does; it is not tied to the
// fake's life, so it outlives a killed driver. Its process ID goes in dir,
// where clean looks for it. Its standard streams are not the fake's, so that
// no reader of the fake's output waits on it.
func startWaiter(id, dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, "wait", "warden-build-"+id)
	cmd.Env = append(os.Environ(), waiterEnv+"=1")
	if err := cmd.Start(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, waiterPIDFile),
		[]byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
}

// waiter is the waiter's process: it waits until it is killed, for an hour
// at most.
func waiter() { time.Sleep(time.Hour) }
