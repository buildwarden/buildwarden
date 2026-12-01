// Package native holds only tests: the files it checks are the scheduled
// native session's permissions, its native-run.sh launcher and its
// native-push.sh push script.
package native

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestNativeSettingsRules guards settings.native.json against the rule shapes
// docs/design/native-allowlist-scratch.md and native-allowlist-scratch-tools.md
// fixed or rejected.
func TestNativeSettingsRules(t *testing.T) {
	raw, err := os.ReadFile("settings.native.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Deny  []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("settings.native.json: %v", err)
	}
	has := func(list []string, rule string) bool {
		for _, r := range list {
			if r == rule {
				return true
			}
		}
		return false
	}
	// The launcher's only route.
	if !has(s.Permissions.Allow, "Bash(tools/workflow/*)") {
		t.Error("allow lacks Bash(tools/workflow/*), which native-run.sh needs")
	}
	for _, r := range s.Permissions.Allow {
		// A "prefix/:*" rule never matches a path below prefix.
		if strings.HasSuffix(r, "/:*)") {
			t.Errorf("allow rule %q ends in /:*", r)
		}
		// "*" spans any text, so this would admit any .scratch/ command.
		if strings.HasPrefix(r, "Bash(.scratch/*/tools") {
			t.Errorf("allow rule %q admits a branch's scripts unchecked", r)
		}
	}
	for _, r := range s.Permissions.Allow {
		// Every push goes through wf commit or native-push.sh (FLOW-17).
		if strings.HasPrefix(r, "Bash(git push") || strings.Contains(r, " push ") ||
			strings.HasSuffix(r, " push)") {
			t.Errorf("allow rule %q allows a push", r)
		}
	}
	for _, rule := range append([]string{
		"Bash(git push*)",
		"Bash(git -C * push*)",
		"Bash(git -C * push origin main*)",
		"Bash(git -C * push origin HEAD:main*)",
		"Bash(git -C * push --force*)",
		"Bash(git -C * push -f*)",
		"Bash(git -C * push * --force*)",
		"Bash(git -C * push origin --delete*)",
		"Bash(git -C * push --mirror*)",
		// The wrapper's API key is in the session's environment and the
		// login keychain (docs/design/native-wrapper-api-key-auth.md, a6).
		"Bash(security find-generic-password:*)",
		"Bash(security find-internet-password:*)",
		"Bash(security dump-keychain:*)",
		"Bash(printenv:*)",
		"Bash(env)",
	}, realHomeDenies...) {
		if !has(s.Permissions.Deny, rule) {
			t.Errorf("deny lacks %s", rule)
		}
	}
}

// realHomeDenies are the rules that keep the unattended session from clearing
// or changing state keyed to the real HOME: Go's caches and configuration,
// warden's cache, the container runtimes' stores, mise's installs and
// settings, and the home directory's dot files
// (docs/design/native-session-real-home-guard.md, Decisions 1-3). The Edit
// rules are checked for presence only, since matches reads Bash rules; the
// design's matcher check is their evidence.
var realHomeDenies = []string{
	"Bash(go clean*)",
	"Bash(go -C * clean*)",
	"Bash(mise*go clean*)",
	"Bash(mise*go -C * clean*)",
	"Bash(powershell*go clean*)",
	"Bash(powershell*go -C * clean*)",
	"Bash(pwsh*go clean*)",
	"Bash(pwsh*go -C * clean*)",
	"Bash(wsl*go clean*)",
	"Bash(wsl*go -C * clean*)",
	"Bash(go env*-w*)",
	"Bash(go env*-u*)",
	"Bash(.scratch/*/dist/warden* clean*--cache*)",
	"Bash(dist/warden* clean*--cache*)",
	"Bash(./warden* clean*--cache*)",
	"Bash(tools/workflow/native/native-run.sh* clean*--cache*)",
	"Bash(go run* clean*--cache*)",
	"Bash(go -C * run* clean*--cache*)",
	"Bash(finch system prune*)",
	"Bash(finch image prune*)",
	"Bash(finch builder prune*)",
	"Bash(finch volume prune*)",
	"Bash(docker system prune*)",
	"Bash(docker image prune*)",
	"Bash(docker builder prune*)",
	"Bash(docker volume prune*)",
	"Bash(podman system prune*)",
	"Bash(podman image prune*)",
	"Bash(podman builder prune*)",
	"Bash(podman volume prune*)",
	"Bash(docker buildx prune*)",
	"Bash(finch vm remove*)",
	"Bash(podman system reset*)",
	"Bash(podman machine rm*)",
	"Bash(podman machine reset*)",
	"Bash(mise cache*)",
	"Bash(mise prune*)",
	"Bash(mise uninstall*)",
	"Bash(mise implode*)",
	"Bash(mise self-update*)",
	"Bash(mise use*)",
	"Bash(mise unuse*)",
	"Bash(mise settings set*)",
	"Bash(mise settings unset*)",
	"Bash(mise settings add*)",
	"Bash(rm *~*)",
	"Bash(rm *$HOME*)",
	"Bash(rm *${HOME}*)",
	"Bash(cp *~*)",
	"Bash(cp *$HOME*)",
	"Bash(cp *${HOME}*)",
	"Bash(mv *~*)",
	"Bash(mv *$HOME*)",
	"Bash(mv *${HOME}*)",
	"Bash(tee *~*)",
	"Bash(tee *$HOME*)",
	"Bash(tee *${HOME}*)",
	"Bash(rm */go/pkg/mod*)",
	"Bash(rm */go-build*)",
	"Bash(rm */.cache/*)",
	"Bash(rm */Library/Caches/*)",
	"Bash(rm */AppData/*)",
	"Bash(find*-delete*)",
	"Edit(~/.finch/**)",
	"Edit(~/.docker/**)",
	"Edit(~/.config/**)",
	"Edit(~/.local/**)",
	"Edit(~/.cache/**)",
	"Edit(~/go/pkg/**)",
	"Edit(~/go/bin/**)",
	"Edit(~/Library/**)",
	"Edit(~/AppData/**)",
	"Edit(~/.ssh/**)",
	"Edit(~/.gitconfig)",
}

// assignment is one leading NAME=value word of a command.
var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=\S*\s+`)

// TestNativeRealHomeDenies holds the real-HOME denies to their purpose under
// matches: the incident's command and the other clears and changes are
// refused, and the routine commands a session runs are still allowed
// (docs/design/native-session-real-home-guard.md, Decision 6).
func TestNativeRealHomeDenies(t *testing.T) {
	raw, err := os.ReadFile("settings.native.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Deny  []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	any := func(rules []string, command string) bool {
		for _, r := range rules {
			if strings.HasPrefix(r, "Bash(") && matches(r, command) {
				return true
			}
		}
		return false
	}
	// A deny matches past any leading assignment, an allow does not past
	// one outside Claude Code's safe list
	// (docs/design/native-allowlist-scratch-tools.md).
	denied := func(command string) bool {
		for {
			if any(s.Permissions.Deny, command) {
				return true
			}
			loc := assignment.FindStringIndex(command)
			if loc == nil {
				return false
			}
			command = command[loc[1]:]
		}
	}
	allowed := func(command string) bool {
		return any(s.Permissions.Allow, command) && !denied(command)
	}
	for _, command := range []string{
		// The incident, as it ran, and other forms of it.
		"go clean -modcache",
		"go clean -x -modcache",
		"go clean -cache",
		"go clean -i ./...",
		"go -C .scratch/x clean -testcache",
		"GOMODCACHE=.scratch/x/m go clean -modcache",
		"mise exec -- go clean -modcache",
		`powershell -Command "go clean -modcache"`,
		`pwsh -Command "go -C .scratch/x clean -cache"`,
		"wsl -- go clean -fuzzcache",
		"go env -w GOFLAGS=-mod=mod",
		"go env -u GOFLAGS",
		".scratch/x/dist/warden clean --cache",
		"dist/warden.exe clean --driver hyperv --cache",
		"./warden clean --cache",
		"tools/workflow/native/native-run.sh -- .scratch/x/dist/warden clean --cache",
		"go run ./cmd/warden clean --cache",
		// Bash(go -C * clean*) also refuses warden's clean without
		// --cache when run by go -C; no record uses that form.
		"go -C .scratch/x run ./cmd/warden clean",
		"finch system prune -a",
		"docker image prune -a",
		"podman volume prune",
		"docker buildx prune -a",
		"podman system reset",
		"podman machine rm",
		"finch vm remove",
		"mise cache clear",
		"mise prune",
		"mise uninstall go@1.26",
		"mise use -g go@1.26",
		"mise settings set experimental true",
		"rm -rf ~/go/pkg/mod",
		"rm -rf /Users/u/go/pkg/mod",
		"rm -rf $HOME/.cache/warden",
		"rm -rf ${HOME}/Library/Caches/warden",
		`rm -rf C:/Users/u/AppData/Local/warden`,
		"mv ~/.finch x",
		"tee ~/.config/warden/config.toml",
		// A read, refused with the writes; cat still serves.
		"cp ~/.finch/finch.yaml .scratch/x/",
		"find ~/go -delete",
		// Removals inside .scratch the rm and find denies also refuse: a
		// second HOME goes whole, by its scratch Makefile's clean target.
		"rm -rf .scratch/x/home2/go/pkg/mod",
		"rm -rf .scratch/x/home2/.cache/warden",
		"rm -rf .scratch/go-build-1",
		"find .scratch/x -name '*.o' -delete",
	} {
		if !denied(command) {
			t.Errorf("%q is not denied", command)
		}
	}
	for _, command := range []string{
		"go test ./...",
		"go -C .scratch/hyperv-clean test ./...",
		"go env GOMODCACHE",
		"go env -json",
		"go run ./cmd/wf",
		".scratch/x/dist/warden clean",
		".scratch/x/dist/warden clean --driver container",
		"dist/warden clean --driver vz",
		"finch vm status",
		"finch image rm warden-holder:x",
		"mise exec -- go test ./...",
		"mise install",
		"mise where go",
		"rm -rf .scratch/x",
		"rm -rf .scratch/t/home2",
		"cp .scratch/x/a .scratch/x/b",
		"cat ~/.finch/finch.yaml",
		"make -C .scratch/x clean",
		"git -C .scratch/x status",
	} {
		if !allowed(command) {
			t.Errorf("%q is not allowed", command)
		}
	}
}

// TestNativeEnvDeny records that Bash(env) refuses bare env, which prints
// the environment and the wrapper's API key in it, and not env with an
// assignment, which runs a command
// (docs/design/native-wrapper-api-key-auth.md, a6).
func TestNativeEnvDeny(t *testing.T) {
	if !matches("Bash(env)", "env") || matches("Bash(env)", "env GOOS=windows go vet ./...") {
		t.Error("Bash(env) should refuse bare env and only it")
	}
}

// matches is the reading of the Claude Code matcher these tests hold the
// settings to: a trailing ":*" matches the prefix alone or followed by a space
// and anything, and every other "*" matches any text, spaces, slashes and
// colons included (docs/design/native-allowlist-scratch.md). Nothing recorded
// of the matcher says a "*" stops at a colon.
func matches(rule, command string) bool {
	p := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")
	if prefix, ok := strings.CutSuffix(p, ":*"); ok {
		return command == prefix || strings.HasPrefix(command, prefix+" ")
	}
	parts := strings.Split(p, "*")
	re := "^"
	for i, part := range parts {
		if i > 0 {
			re += ".*"
		}
		re += regexp.QuoteMeta(part)
	}
	return regexp.MustCompile(re + "$").MatchString(command)
}

// TestNativePushRules records, under matches, why the push allows went: the
// old allow admitted a push to another branch and a remote delete, which the
// new denies refuse; and the cost of the second deny, a commit message that
// contains " push", which the -F form avoids (FLOW-17).
func TestNativePushRules(t *testing.T) {
	const oldAllow = "Bash(git push origin feat/*)"
	for _, c := range []struct {
		rule, command string
		want          bool
	}{
		{oldAllow, "git push origin feat/x:workflow", true},
		{oldAllow, "git push origin feat/x :feat/other", true},
		{oldAllow, "git push origin feat/x --force", true},
		{"Bash(git push*)", "git push origin feat/x:workflow", true},
		{"Bash(git push*)", "git push origin feat/x :feat/other", true},
		{"Bash(git -C * push*)", "git -C .scratch/x push origin feat/x:workflow", true},
		{"Bash(git -C * push*)", "git -C .scratch/x push origin feat/x :feat/other", true},
		{"Bash(git -C * push*)", "git -C .dev/workflow push origin workflow", true},
		// The false positive, and the form that avoids it.
		{"Bash(git -C * push*)", `git -C .scratch/x commit -m "a push fix"`, true},
		{"Bash(git -C * push*)", "git -C .scratch/x commit -F ../x.msg", false},
		{"Bash(git push*)", "tools/workflow/native/native-push.sh x", false},
		{"Bash(git -C * push*)", "tools/workflow/native/native-push.sh x", false},
		// The tag script is the session's route for a due tag; its own push
		// form stays denied.
		{"Bash(tools/workflow/native/native-tag.sh:*)",
			"tools/workflow/native/native-tag.sh o/r v0.1.0-dev.1", true},
		{"Bash(git -C * push*)", "tools/workflow/native/native-tag.sh o/r v0.1.0-dev.1",
			false},
		{"Bash(git -C * push*)",
			"git -C .dev/checkouts/o/r push origin refs/tags/v1:refs/tags/v1", true},
		{"Bash(git status:*)", "git status --short", true},
		{"Bash(git status:*)", "git statusx", false},
	} {
		if got := matches(c.rule, c.command); got != c.want {
			t.Errorf("%s on %q: %v, want %v", c.rule, c.command, got, c.want)
		}
	}
}

// launcherCase is one run of native-run.sh: its arguments, and the stdout and
// exit status expected. An empty want means refused with exit 2.
type launcherCase struct {
	name string
	args []string
	want string
	code int
}

// TestNativeRun runs native-run.sh in the repository newLauncherRepo builds.
func TestNativeRun(t *testing.T) {
	launcher, repo := launcherSetup(t)
	const (
		x  = ".scratch/t/tools/x.sh"
		w  = ".scratch/t/dist/warden"
		a  = "WARDEN_A=1"
		s2 = ".scratch/w/r/i"
	)
	args := func(a ...string) []string { return a }
	tests := []launcherCase{
		{"script", args("--", x), "x WARDEN_A=\n", 0},
		{"script with variable", args("WARDEN_A=a b", "--", x), "x WARDEN_A=a b\n",
			0},
		{"warden with variable", args(a, "--", w), "warden WARDEN_A=1\n", 0},
		{"exit status", args("WARDEN_EXIT=7", "--", w), "warden WARDEN_A=\n", 7},
		{"root dist/warden", args(a, "--", "dist/warden-x"), "root-dist WARDEN_A=1\n", 0},
		{"root ./warden", args(a, "--", "./warden"), "root WARDEN_A=1\n", 0},
		{"non-WARDEN name", args("PATH=/x", "--", w), "", 2},
		{"lower-case name", args("WARDEN_a=1", "--", w), "", 2},
		{"secret name", args("WARDEN_X_PASSWORD=1", "--", w), "", 2},
		{"token name", args("WARDEN_X_TOKEN=1", "--", x), "", 2},
		{"word before --", args(a, w), "", 2},
		{"assignment only", args(a), "", 2},
		{"no command", args(a, "--"), "", 2},
		{"other command", args(a, "--", "sh", "-c", "echo bad"), "", 2},
		{"go run", args(a, "--", "go", "run", "."), "", 2},
		{"go -C not .scratch", args(a, "--", "go", "-C", "..", "test"), "", 2},
		{"go -C nested", args(a, "--", "go", "-C", ".scratch/a/b", "test"), "", 2},
		{"dotdot component", args("--", ".scratch/t/tools/../tools/x.sh"), "", 2},
		{"dot component", args("--", ".scratch/t/tools/./x.sh"), "", 2},
		{"empty component", args("--", ".scratch/t/tools//x.sh"), "", 2},
		{"dotdot name", args("--", ".scratch/../tools/x.sh"), "", 2},
		{"dotdot in warden path", args(a, "--", w+"/../../tools/x.sh"), "", 2},
		{"dotdot after warden", args(a, "--", w+"/../x"), "", 2},
		{"untracked script", args("--", ".scratch/t/tools/y.sh"), "", 2},
		{"branch tools/workflow", args("--", ".scratch/t/tools/workflow/z.sh"), "", 2},
		{"workflow, empty", args("--", ".scratch/t/tools//workflow/z.sh"), "", 2},
		// Each of the next two passes every check but one: tools/x.sh is
		// tracked in each, by the main repository for .scratch/p.
		{"plain directory", args("--", ".scratch/p/tools/x.sh"), "", 2},
		{"other repository", args("--", ".scratch/o/tools/x.sh"), "", 2},
		{"warden without variable", args("--", w), "", 2},
		{"script name with space", args("--", ".scratch/t/x.sh foo/tools/bar"), "", 2},
		// A second repository's worktree, .scratch/<owner>/<repo>/<item>.
		{"second script", args("--", s2+"/tools/x.sh"), "w-x WARDEN_A=\n", 0},
		{"second warden", args(a, "--", s2+"/dist/warden"), "w-warden WARDEN_A=1\n", 0},
		{"second, no clone", args("--", ".scratch/n/r/i/tools/x.sh"), "", 2},
		{"second warden, no clone", args(a, "--", ".scratch/n/r/i/dist/warden"), "", 2},
		{"second, other repository", args("--", ".scratch/w/r/j/tools/x.sh"), "", 2},
		{"second warden, other repository", args(a, "--", ".scratch/w/r/j/dist/warden"),
			"", 2},
		{"second untracked", args("--", s2+"/tools/y.sh"), "", 2},
		{"second tools/workflow", args("--", s2+"/tools/workflow/z.sh"), "", 2},
		{"second dotdot path", args("--", s2+"/tools/../tools/x.sh"), "", 2},
		{"second dotdot name", args("--", ".scratch/w/../r/tools/x.sh"), "", 2},
		{"two components", args("--", ".scratch/w/r/tools/x.sh"), "", 2},
		{"four components", args("--", s2+"/k/tools/x.sh"), "", 2},
		{"go -C second, other repository", args(a, "--", "go", "-C", ".scratch/w/r/j",
			"test"), "", 2},
		{"go -C second, no clone", args(a, "--", "go", "-C", ".scratch/n/r/i", "test"),
			"", 2},
	}
	// An untracked file named "x*" matches the tracked x.sh as a glob.
	// Windows file names cannot hold "*".
	if runtime.GOOS != "windows" {
		glob := launcherCase{"glob name", args("--", ".scratch/t/tools/x*"), "", 2}
		tests = append(tests, glob)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runLauncher(t, launcher, repo, tc.args)
			if code != tc.code || stdout != tc.want {
				t.Fatalf("exit %d, stdout %q; want exit %d, stdout %q (stderr %q)",
					code, stdout, tc.code, tc.want, stderr)
			}
			if tc.want == "" {
				checkRefusal(t, stderr)
			}
		})
	}

	// The relative .scratch/ paths it checks are the session's only from the
	// checkout root.
	stdout, _, code := runLauncher(t, launcher, filepath.Join(repo, "tools"), args("--", x))
	if code != 2 || stdout != "" {
		t.Errorf("ran from a subdirectory: exit %d, stdout %q", code, stdout)
	}
}

// TestNativeRunGo runs the go forms on the package gopkg, whose test fails
// unless WARDEN_A reaches it. go test's output carries a timing, so only its
// start is compared.
func TestNativeRunGo(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not found")
	}
	launcher, repo := launcherSetup(t)
	args := func(a ...string) []string { return a }
	const a, p = "WARDEN_A=1", "./gopkg"
	tests := []launcherCase{
		{"go test", args(a, "--", "go", "test", p), "ok", 0},
		{"go -C test", args(a, "--", "go", "-C", ".scratch/t", "test", p), "ok", 0},
		{"go -C second", args(a, "--", "go", "-C", ".scratch/w/r/i", "test", p), "ok", 0},
		{"variable empty", args("WARDEN_A=", "--", "go", "test", p), "--- FAIL", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runLauncher(t, launcher, repo, tc.args)
			if code != tc.code || !strings.HasPrefix(stdout, tc.want) {
				t.Fatalf("exit %d, stdout %q; want exit %d, stdout from %q (%q)",
					code, stdout, tc.code, tc.want, stderr)
			}
		})
	}
}

// launcherSetup skips without sh or git, and returns the launcher's absolute
// path and a repository from newLauncherRepo.
func launcherSetup(t *testing.T) (string, string) {
	t.Helper()
	for _, tool := range []string{"sh", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not found", tool)
		}
	}
	launcher, err := filepath.Abs("native-run.sh")
	if err != nil {
		t.Fatal(err)
	}
	return launcher, newLauncherRepo(t)
}

// checkRefusal fails unless stderr is one native-run.sh line.
func checkRefusal(t *testing.T, stderr string) {
	t.Helper()
	t.Log(stderr)
	oneLine := strings.Count(stderr, "\n") == 1
	if !strings.HasPrefix(stderr, "native-run.sh: ") || !oneLine {
		t.Errorf("not one native-run.sh line: %q", stderr)
	}
}

// newLauncherRepo returns a temporary repository whose worktree .scratch/t
// holds a tracked tools/x.sh, a tracked tools/workflow/z.sh, a tracked Go
// package gopkg whose test needs WARDEN_A, an untracked tools/y.sh, an
// untracked tools/x* (not on Windows) and an untracked stub dist/warden. .scratch/p is a plain
// directory whose tools/x.sh the main repository tracks; .scratch/o is a
// separate repository that tracks its tools/x.sh. The root holds untracked
// stubs dist/warden-x and warden. secondRepos adds the second
// repositories' worktrees. Every stub prints its name and WARDEN_A, and
// exits with WARDEN_EXIT.
func newLauncherRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cfg := []string{"-c", "user.name=t", "-c", "user.email=t@t",
			"-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}
		cmd := exec.Command("git", append(cfg, args...)...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	stub := func(name string, path ...string) {
		t.Helper()
		file := filepath.Join(append([]string{repo}, path...)...)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		body := "#!/bin/sh\necho \"" + name + " WARDEN_A=$WARDEN_A\"\n" +
			"exit ${WARDEN_EXIT:-0}\n"
		if err := os.WriteFile(file, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(body string, path ...string) {
		t.Helper()
		file := filepath.Join(append([]string{repo}, path...)...)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	stub("x", "tools", "x.sh")
	stub("z", "tools", "workflow", "z.sh")
	stub("p", ".scratch", "p", "tools", "x.sh")
	write("module example.test/launcher\n\ngo 1.21\n", "go.mod")
	write("package gopkg\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"+
		"func TestVar(t *testing.T) {\n\tif os.Getenv(\"WARDEN_A\") == \"\" {\n"+
		"\t\tt.Fatal(\"WARDEN_A unset\")\n\t}\n}\n", "gopkg", "v_test.go")
	git("add", "tools", "go.mod", "gopkg", filepath.Join(".scratch", "p"))
	git("commit", "-q", "-m", "stubs")
	git("worktree", "add", "-q", "--detach", filepath.Join(".scratch", "t"))
	stub("y", ".scratch", "t", "tools", "y.sh")
	if runtime.GOOS != "windows" {
		stub("glob", ".scratch", "t", "tools", "x*")
	}
	stub("warden", ".scratch", "t", "dist", "warden")
	stub("root-dist", "dist", "warden-x")
	stub("root", "warden")
	stub("o", ".scratch", "o", "tools", "x.sh")
	git("-C", filepath.Join(".scratch", "o"), "init", "-q")
	git("-C", filepath.Join(".scratch", "o"), "add", "tools")
	git("-C", filepath.Join(".scratch", "o"), "commit", "-q", "-m", "stub")
	secondRepos(t, repo, git, stub, write)
	return repo
}

// secondRepos adds to newLauncherRepo's repository a clone of a second
// repository at .dev/checkouts/w/r, tracking tools/x.sh, tools/workflow/z.sh
// and the package gopkg, with its worktree .scratch/w/r/i holding an
// untracked tools/y.sh and dist/warden; .scratch/w/r/j, a worktree of the
// main repository, which tracks tools/x.sh too, with an untracked
// dist/warden; and .scratch/n/r/i, a worktree of a repository with no clone
// under .dev/checkouts, tracking tools/x.sh, with an untracked dist/warden.
func secondRepos(t *testing.T, repo string, git func(...string),
	stub func(string, ...string), write func(string, ...string)) {
	t.Helper()
	clone := filepath.Join(".dev", "checkouts", "w", "r")
	stub("w-x", ".dev", "checkouts", "w", "r", "tools", "x.sh")
	stub("w-z", ".dev", "checkouts", "w", "r", "tools", "workflow", "z.sh")
	write("module example.test/second\n\ngo 1.21\n", ".dev", "checkouts", "w", "r", "go.mod")
	write("package gopkg\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"+
		"func TestVar(t *testing.T) {\n\tif os.Getenv(\"WARDEN_A\") == \"\" {\n"+
		"\t\tt.Fatal(\"WARDEN_A unset\")\n\t}\n}\n",
		".dev", "checkouts", "w", "r", "gopkg", "v_test.go")
	git("-C", clone, "init", "-q")
	git("-C", clone, "add", "tools", "go.mod", "gopkg")
	git("-C", clone, "commit", "-q", "-m", "second")
	git("-C", clone, "worktree", "add", "-q", "--detach",
		filepath.Join("..", "..", "..", "..", ".scratch", "w", "r", "i"))
	stub("w-y", ".scratch", "w", "r", "i", "tools", "y.sh")
	stub("w-warden", ".scratch", "w", "r", "i", "dist", "warden")
	git("worktree", "add", "-q", "--detach", filepath.Join(".scratch", "w", "r", "j"))
	stub("j-warden", ".scratch", "w", "r", "j", "dist", "warden")

	// A repository outside the checkout, whose worktree sits where a clone's
	// would, but with no clone at .dev/checkouts/n/r.
	far := t.TempDir()
	cmd := exec.Command("git", "init", "-q", far)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(far, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "#!/bin/sh\necho n-x\n"
	err := os.WriteFile(filepath.Join(far, "tools", "x.sh"), []byte(body), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	git("-C", far, "add", "tools")
	git("-C", far, "commit", "-q", "-m", "far")
	git("-C", far, "worktree", "add", "-q", "--detach",
		filepath.Join(repo, ".scratch", "n", "r", "i"))
	stub("n-warden", ".scratch", "n", "r", "i", "dist", "warden")
}

// runLauncher runs the launcher with sh in dir and returns its stdout, stderr
// and exit status.
func runLauncher(t *testing.T, launcher, dir string, args []string) (string, string, int) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{launcher}, args...)...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		return stdout.String(), stderr.String(), ee.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	return stdout.String(), stderr.String(), 0
}

// TestNativeClonesRules: a session makes a worktree of a second
// repository's clone with the two narrow allows, and runs no other git
// command in the clone; every push from a clone stays denied, so
// native-push.sh is the only route (docs/design/loop-repository.md).
func TestNativeClonesRules(t *testing.T) {
	raw, err := os.ReadFile("settings.native.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Deny  []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	any := func(rules []string, command string) bool {
		for _, r := range rules {
			if matches(r, command) {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		command       string
		allow, denied bool
	}{
		{"git -C .dev/checkouts/o/r fetch origin", true, false},
		{"git -C .dev/checkouts/o/r worktree add ../../../../.scratch/o/r/x feat/x", true,
			false},
		{"git -C .dev/checkouts/o/r commit -m x", false, false},
		{"git -C .dev/checkouts/o/r checkout main", false, false},
		{"git -C .dev/checkouts/o/r reset --hard", false, false},
		{"git -C .dev/checkouts/o/r config user.name x", false, false},
		{"git -C .dev/checkouts/o/r push origin feat/x", false, true},
		{"git -C .dev/checkouts/o/r push --force origin feat/x", false, true},
		{"git -C .dev/checkouts/o/r push origin main", false, true},
	} {
		if got := any(s.Permissions.Allow, c.command); got != c.allow {
			t.Errorf("%q allowed %v, want %v", c.command, got, c.allow)
		}
		if got := any(s.Permissions.Deny, c.command); got != c.denied {
			t.Errorf("%q denied %v, want %v", c.command, got, c.denied)
		}
	}
}

// TestNoPipeIntoGrepQ: no native script pipes a command into grep -q. Under
// pipefail grep -q exits at its first match, the writer takes SIGPIPE on its
// next write, and the pipeline exits 141, which read as "no match"
// (docs/design/native-loop-fixes.md, fix 10). The scripts capture the output
// first and test it with case or a match.
func TestNoPipeIntoGrepQ(t *testing.T) {
	scripts, err := filepath.Glob("*.sh")
	if err != nil || len(scripts) == 0 {
		t.Fatalf("no native scripts: %v", err)
	}
	shape := regexp.MustCompile(`\| *grep +-[a-zA-Z]*q`)
	for _, f := range scripts {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if shape.MatchString(line) {
				t.Errorf("%s:%d pipes into grep -q: %s", f, i+1,
					strings.TrimSpace(line))
			}
		}
	}
	// The shape is what the test looks for.
	for _, c := range []struct {
		line string
		want bool
	}{
		{`pmset -g batt | grep -q "AC Power"`, true},
		{`printf '%s' "$auth" | grep -Eq x`, true},
		{`pmset -g sched |grep -qi wake`, true},
		{`grep -qx 'status: done' "$q"`, false},
		{`ls | grep x`, false},
	} {
		if got := shape.MatchString(c.line); got != c.want {
			t.Errorf("%q: matched %v, want %v", c.line, got, c.want)
		}
	}
}

// TestInstallMacosFinch sources install-macos.sh and runs check_host's
// container-any and macos-finch branches against fake finch, docker and
// podman scripts: finch is asked only `finch vm status`, at most once a
// run, and a VM that is not Running is a warn naming its fix, never a FAIL
// (docs/design/install-check-finch-vm-stopped.md).
func TestInstallMacosFinch(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	// Git Bash cannot be handed a Windows temporary directory as its PATH,
	// and the script is macOS's.
	if runtime.GOOS == "windows" {
		t.Skip("the fakes need a POSIX PATH")
	}
	script, err := filepath.Abs("install-macos.sh")
	if err != nil {
		t.Fatal(err)
	}
	const (
		stopped = "finch's VM is Stopped (finch vm status; " +
			"this check does not start it): finch vm start"
		none    = "finch has no VM (finch vm status: Nonexistent): finch vm init"
		failed  = "finch vm status failed: run it to see why"
		unknown = "finch's VM is 'Starting' (finch vm status)"
	)
	both := []string{"container-any", "macos-finch"}
	warns := func(s string) []string {
		return []string{"warn  " + s + " (container-any)", "warn  " + s + " (macos-finch)"}
	}
	// state is what the fake finch vm status prints, "!" to exit 1 and ""
	// for no finch on PATH; docker says whether docker info answers.
	for _, c := range []struct {
		name, state string
		docker      bool
		hosts       []string
		want        []string
	}{
		{"running", "Running", false, both, []string{
			"ok    container runtime: finch (container-any)",
			"ok    finch, VM Running (macos-finch)"}},
		{"stopped", "Stopped\n", false, both, warns(stopped)},
		{"nonexistent", "Nonexistent", false, both, warns(none)},
		{"status fails", "!", false, both, warns(failed)},
		{"unknown word", "  Starting \n", false, both, warns(unknown)},
		{"docker answers", "Stopped", true, []string{"container-any"}, []string{
			"ok    container runtime: docker (container-any)"}},
		{"no finch", "", false, both, []string{
			"warn  no working docker/podman/finch: container-any work will fail",
			"warn  no finch: macos-finch work will fail"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakes := t.TempDir()
			writeFakeRuntimes(t, fakes, c.state, c.docker)
			out := runCheckHosts(t, bash, script, fakes, c.state, c.hosts)
			if strings.Join(out, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("printed\n%s\nwant\n%s", strings.Join(out, "\n"),
					strings.Join(c.want, "\n"))
			}
			if strings.Contains(strings.Join(out, "\n"), "FAIL") {
				t.Errorf("printed a FAIL: %q", out)
			}
			finch := finchCalls(t, filepath.Join(fakes, "calls"))
			switch {
			case len(finch) > 1:
				t.Errorf("finch asked %d times: %q", len(finch), finch)
			case len(finch) == 1 && finch[0] != "finch vm status":
				t.Errorf("ran %q, want only finch vm status", finch[0])
			case c.docker && len(finch) != 0:
				t.Errorf("finch asked though docker answered: %q", finch)
			}
		})
	}
}

// writeFakeRuntimes writes fake docker, podman and, unless state is "",
// finch scripts to dir. Each appends its arguments to $CALLS; docker info
// answers when docker is true, podman info never; finch exits 1 when state
// is "!" and otherwise prints $FINCH_STATE for vm status.
func writeFakeRuntimes(t *testing.T, dir, state string, docker bool) {
	t.Helper()
	fake := func(name, body string) {
		sh := "#!/bin/sh\necho \"" + name + " $*\" >>\"$CALLS\"\n" + body
		err := os.WriteFile(filepath.Join(dir, name), []byte(sh), 0o755)
		if err != nil {
			t.Fatal(err)
		}
	}
	dockerExit := "1"
	if docker {
		dockerExit = "0"
	}
	fake("docker", "exit "+dockerExit+"\n")
	fake("podman", "exit 1\n")
	switch state {
	case "":
	case "!":
		fake("finch", "exit 1\n")
	default:
		fake("finch", `[ "$*" = "vm status" ] && printf '%s' "$FINCH_STATE"`+"\n")
	}
}

// runCheckHosts sources script under bash, sets PATH to fakes only, runs
// check_host on each host and returns the printed lines, trimmed.
func runCheckHosts(t *testing.T, bash, script, fakes, state string, hosts []string) []string {
	t.Helper()
	// The script prepends Homebrew's directories to PATH when it is
	// sourced, so the fakes' PATH is set after it.
	run := `source "$1"; shift; PATH=$FAKES; for h; do check_host "$h"; done`
	args := append([]string{"-c", run, "test", script}, hosts...)
	cmd := exec.Command(bash, args...)
	cmd.Env = append(os.Environ(), "FAKES="+fakes, "CALLS="+filepath.Join(fakes, "calls"),
		"FINCH_STATE="+state)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		lines = append(lines, strings.TrimSpace(l))
	}
	return lines
}

// finchCalls returns the finch lines of the fakes' call log at path.
func finchCalls(t *testing.T, path string) []string {
	t.Helper()
	log, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var finch []string
	for _, l := range strings.Split(string(log), "\n") {
		if strings.HasPrefix(l, "finch") {
			finch = append(finch, l)
		}
	}
	return finch
}

// testKey stands in for an API key: the fake security prints it, and no
// line the scripts print may hold it (FLOW-18).
const testKey = "sk-ant-test-not-a-key"

// fakeSecurity is the fake security: it appends its arguments to $CALLS
// and, as $SECURITY says, prints testKey ("key"), prints nothing ("empty")
// or fails with exit 44 ("missing").
const fakeSecurity = `echo "security $*" >>"$CALLS"
case "$SECURITY" in
key) printf '%s\n' "` + testKey + `" ;;
empty) ;;
*) echo "security: The specified item could not be found in the keychain." >&2; exit 44 ;;
esac
`

// writeFakeSecurity writes fakeSecurity and a fake uname, which prints
// $UNAME so Linux can run the Darwin branch, to dir.
func writeFakeSecurity(t *testing.T, dir string) {
	t.Helper()
	for name, body := range map[string]string{
		"security": fakeSecurity,
		"uname":    `printf '%s\n' "$UNAME"` + "\n",
	} {
		err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755)
		if err != nil {
			t.Fatal(err)
		}
	}
}

// keyEnv returns the test's environment without the variables that steer
// the key's source, plus extra.
func keyEnv(extra ...string) []string {
	var env []string
	for _, e := range os.Environ() {
		name, _, _ := strings.Cut(e, "=")
		switch name {
		case "ANTHROPIC_API_KEY", "BW_KEYCHAIN_SERVICE", "BW_KEYCHAIN_ACCOUNT":
			continue
		}
		env = append(env, e)
	}
	return append(env, extra...)
}

// posixBash returns bash, skipping the test where there is none or where
// the fakes cannot be put on a POSIX PATH.
func posixBash(t *testing.T) string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	if runtime.GOOS == "windows" {
		t.Skip("the fakes need a POSIX PATH")
	}
	return bash
}

// The keychain item's default names, and what the scripts say about them.
const (
	defSvc  = "com.buildwarden.native-tick"
	defAcct = "anthropic-api-key"
	defItem = "(service " + defSvc + ", account " + defAcct
	defFix  = "add it with security add-generic-password -s " + defSvc +
		" -a " + defAcct + " -w"
	defRead    = "security find-generic-password -s " + defSvc + " -a " + defAcct + " -w"
	fromChain  = "auth: API key from the login keychain " + defItem + ")"
	cannotRead = "stop: cannot read the Anthropic API key from the login keychain " + defItem
)

// TestNativeTickAPIKey runs native-tick.sh's api_key against a fake
// security: on Darwin it reads the named keychain item, logs where the key
// came from and never the key, and a key it cannot read stops the run with
// one line naming the item and the fix; off Darwin, and with
// ANTHROPIC_API_KEY set, it reads nothing
// (docs/design/native-wrapper-api-key-auth.md).
func TestNativeTickAPIKey(t *testing.T) {
	bash := posixBash(t)
	raw, err := os.ReadFile("native-tick.sh")
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?ms)^api_key\(\) \{\n.*?^\}\n`).Find(raw)
	if fn == nil {
		t.Fatal("native-tick.sh has no api_key")
	}
	// The wrapper's stop prints its reason and exits 1; the last line
	// reports key for the test alone.
	run := "set -euo pipefail\n" +
		`stop() { echo "stop: $1"; exit 1; }` + "\n" + string(fn) +
		`PATH=$FAKES; api_key; printf 'key=[%s]\n' "$key"`
	overrides := []string{"BW_KEYCHAIN_SERVICE=bw-test-svc",
		"BW_KEYCHAIN_ACCOUNT=bw-test-acct"}
	fromEnv := []string{"ANTHROPIC_API_KEY=sk-ant-test-from-env"}
	for _, c := range []struct {
		name, uname, security string
		env                   []string
		code                  int
		line                  string // what api_key prints
		key                   string // "" when it stops
		calls                 string
	}{
		{"keychain", "Darwin", "key", nil, 0, fromChain, testKey, defRead},
		{"overrides", "Darwin", "key", overrides, 0,
			"auth: API key from the login keychain " +
				"(service bw-test-svc, account bw-test-acct)",
			testKey,
			"security find-generic-password -s bw-test-svc -a bw-test-acct -w"},
		{"missing", "Darwin", "missing", nil, 1,
			cannotRead + "; security exit 44): " + defFix, "", defRead},
		{"empty", "Darwin", "empty", nil, 1,
			cannotRead + "; security exit 0): " + defFix, "", defRead},
		{"not macOS", "Linux", "key", nil, 0,
			"auth: claude's own login (not macOS)", "", ""},
		{"environment", "Darwin", "key", fromEnv, 0,
			"auth: ANTHROPIC_API_KEY from the environment",
			"sk-ant-test-from-env", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakes := t.TempDir()
			writeFakeSecurity(t, fakes)
			calls := filepath.Join(fakes, "calls")
			cmd := exec.Command(bash, "-c", run)
			cmd.Env = keyEnv(append([]string{"FAKES=" + fakes, "CALLS=" + calls,
				"UNAME=" + c.uname, "SECURITY=" + c.security}, c.env...)...)
			out, code := runCode(t, cmd)
			if code != c.code {
				t.Errorf("exit %d, want %d: %s", code, c.code, out)
			}
			want := c.line
			if c.code == 0 {
				want += "\nkey=[" + c.key + "]"
			}
			if got := strings.TrimRight(out, "\n"); got != want {
				t.Errorf("printed\n%s\nwant\n%s", got, want)
			}
			if strings.Contains(c.line, "sk-ant-") {
				t.Errorf("api_key printed the key: %q", c.line)
			}
			got, err := os.ReadFile(calls)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if strings.TrimSpace(string(got)) != c.calls {
				t.Errorf("security calls %q, want %q", got, c.calls)
			}
		})
	}
}

// runCode runs cmd and returns its combined output and exit code.
func runCode(t *testing.T, cmd *exec.Cmd) (string, int) {
	t.Helper()
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return string(out), exit.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(out), 0
}

// TestInstallMacosAPIKey sources install-macos.sh and runs api_key_check
// against the fake security: a readable key is ok, a missing one a warn
// naming the fix, never a FAIL, and the key is never printed.
func TestInstallMacosAPIKey(t *testing.T) {
	bash := posixBash(t)
	script, err := filepath.Abs("install-macos.sh")
	if err != nil {
		t.Fatal(err)
	}
	const (
		noKey    = "warn  no readable API key in the login keychain "
		stopping = "): scheduled runs stop before claude starts; "
	)
	for _, c := range []struct {
		name, security string
		env            []string
		want           string
	}{
		{"present", "key", nil, "ok    API key in the login keychain " + defItem + ")"},
		{"missing", "missing", nil, noKey + defItem + stopping + defFix},
		{"override", "missing", []string{"BW_KEYCHAIN_SERVICE=bw-test-missing"},
			noKey + "(service bw-test-missing, account " + defAcct + stopping +
				"add it with security add-generic-password " +
				"-s bw-test-missing -a " +
				defAcct + " -w"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakes := t.TempDir()
			writeFakeSecurity(t, fakes)
			// The script prepends Homebrew's directories to PATH when it
			// is sourced, so the fakes' PATH is set after it.
			run := `source "$1"; PATH=$FAKES; api_key_check`
			cmd := exec.Command(bash, "-c", run, "test", script)
			calls := "CALLS=" + filepath.Join(fakes, "calls")
			cmd.Env = keyEnv(append([]string{"FAKES=" + fakes, calls,
				"SECURITY=" + c.security}, c.env...)...)
			out, code := runCode(t, cmd)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, out)
			}
			if got := strings.TrimSpace(out); got != c.want {
				t.Errorf("printed\n%s\nwant\n%s", got, c.want)
			}
			if strings.Contains(out, "FAIL") || strings.Contains(out, testKey) {
				t.Errorf("printed a FAIL or the key: %s", out)
			}
		})
	}
}

// TestInstallMacosPlistEnv sources install-macos.sh and runs plist_env:
// the plist holds the keychain item's names when they are set at install
// time, escaped, and never the key, whatever the environment holds.
func TestInstallMacosPlistEnv(t *testing.T) {
	bash := posixBash(t)
	script, err := filepath.Abs("install-macos.sh")
	if err != nil {
		t.Fatal(err)
	}
	fromEnv := "ANTHROPIC_API_KEY=sk-ant-test-from-env"
	for _, c := range []struct {
		name string
		env  []string
		want string
	}{
		{"no names", []string{fromEnv}, ""},
		{"names", []string{fromEnv, "BW_KEYCHAIN_SERVICE=bw-test-svc",
			"BW_KEYCHAIN_ACCOUNT=bw&acct"},
			"<key>EnvironmentVariables</key>\n  <dict>" +
				"<key>BW_KEYCHAIN_SERVICE</key><string>bw-test-svc</string>" +
				"<key>BW_KEYCHAIN_ACCOUNT</key>" +
				"<string>bw&amp;acct</string></dict>"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command(bash, "-c", `source "$1"; plist_env`, "test", script)
			cmd.Env = keyEnv(c.env...)
			out, code := runCode(t, cmd)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, out)
			}
			if got := strings.TrimSpace(out); got != c.want {
				t.Errorf("plist_env printed\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

// TestNoXtraceNoKeyInPlist reads the wrapper and the install script: xtrace
// would print the key to the run log, and the plist holds the keychain
// item's names, never the key (docs/design/native-wrapper-api-key-auth.md).
func TestNoXtraceNoKeyInPlist(t *testing.T) {
	xtrace := regexp.MustCompile(`(?m)^[^#]*\bset\s+(-[a-zA-Z]*x|-o\s+xtrace)`)
	for _, f := range []string{"native-tick.sh", "install-macos.sh"} {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := xtrace.Find(raw); m != nil {
			t.Errorf("%s turns on xtrace: %s", f, m)
		}
	}
	raw, err := os.ReadFile("install-macos.sh")
	if err != nil {
		t.Fatal(err)
	}
	plist := regexp.MustCompile(`(?ms)<<PLIST\n.*?^PLIST$`).Find(raw)
	env := regexp.MustCompile(`(?ms)^plist_env\(\) \{\n.*?^\}\n`).Find(raw)
	if plist == nil || env == nil {
		t.Fatal("install-macos.sh has no plist heredoc or no plist_env")
	}
	for _, part := range [][]byte{plist, env} {
		if bytes.Contains(part, []byte("ANTHROPIC_API_KEY")) {
			t.Errorf("the plist names ANTHROPIC_API_KEY:\n%s", part)
		}
	}
	// The shape is what the test looks for.
	for _, c := range []struct {
		line string
		want bool
	}{
		{"set -x", true},
		{"set -euxo pipefail", true},
		{"set -o xtrace", true},
		{"set -euo pipefail", false},
		{"# never set -x", false},
	} {
		if got := xtrace.MatchString(c.line); got != c.want {
			t.Errorf("%q: matched %v, want %v", c.line, got, c.want)
		}
	}
}

// nativeTickFunc returns shell function name's definition from
// native-tick.sh, failing the test when the script has none.
func nativeTickFunc(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("native-tick.sh")
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?ms)^` + regexp.QuoteMeta(name) + `\(\) \{\n.*?^\}\n`).Find(raw)
	if fn == nil {
		t.Fatalf("native-tick.sh has no %s", name)
	}
	return string(fn)
}

// writeFile writes body to path under dir, making its directories.
func writeFile(t *testing.T, dir, path, body string) {
	t.Helper()
	p := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestNativeTickItemDone runs native-tick.sh's item_done against queue
// files: an item is done when its file in queue/ or queue/done/ has the
// top-level line status: done, and only then
// (docs/design/native-cleanup-done-items.md, D1).
func TestNativeTickItemDone(t *testing.T) {
	bash := posixBash(t)
	run := "set -euo pipefail\n" + nativeTickFunc(t, "item_done") +
		`if item_done "$ITEM"; then echo done; else echo open; fi`
	for _, c := range []struct {
		name, path, body, want string
	}{
		{"done under queue/done/", "queue/done/x.yaml",
			"feature: x\nstatus: done\n", "done"},
		{"done under queue/", "queue/x.yaml", "feature: x\nstatus: done\n", "done"},
		{"open", "queue/x.yaml", "feature: x\nstatus: in_progress\n", "open"},
		{"no file", "", "", "open"},
		{"comment", "queue/done/x.yaml",
			"feature: x\nstatus: in_progress # not status: done\n", "open"},
		{"step's status", "queue/x.yaml",
			"feature: x\nstatus: in_progress\nsteps:\n  - id: a\n" +
				"    status: done\n", "open"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if c.path != "" {
				writeFile(t, dir, filepath.Join(".dev/workflow", c.path), c.body)
			}
			cmd := exec.Command(bash, "-c", run)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "ITEM=x")
			out, code := runCode(t, cmd)
			if code != 0 || strings.TrimSpace(out) != c.want {
				t.Errorf("exit %d, printed %q, want %q", code, out, c.want)
			}
		})
	}
}

// TestNativeTickCleanDoneItem runs native-tick.sh's clean_worktrees in a
// checkout whose origin keeps both item branches: feat/x merged into main,
// feat/y not. A done item's clean worktree goes and its branch is deleted
// only when merged, an open item's stays, and a dirty one is named and
// fails the run (docs/design/native-cleanup-done-items.md, FLOW-16).
func TestNativeTickCleanDoneItem(t *testing.T) {
	bash := posixBash(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found")
	}
	// note_leftover is the wrapper's; item_trunk stands in for wf trunk.
	run := "set -euo pipefail\n" +
		`note_leftover() { leftover="${leftover:+$leftover; }$1"; }` + "\n" +
		`clean_scratch_dir() { note_leftover "scratch $1"; }` + "\n" +
		`item_trunk() { echo main; }` + "\n" +
		nativeTickFunc(t, "item_done") + nativeTickFunc(t, "clean_worktrees") +
		`repo=$PWD clones="" leftover="" dirty_worktree=""` + "\n" +
		`clean_worktrees >/dev/null 2>&1` + "\n" +
		`printf 'leftover=[%s] dirty=[%s]\n' "$leftover" "$dirty_worktree"`
	for _, c := range []struct {
		name        string
		queue       map[string]string // queue file -> status
		dirty       string            // worktree left with a change
		gone, kept  []string          // worktrees after the run
		deleted     []string          // local branches after the run
		leftover    string
		dirtyMarker string
	}{
		{name: "done, origin branch kept",
			queue: map[string]string{"done/x": "done", "y": "in_progress"},
			gone:  []string{"x"}, kept: []string{"y"}, deleted: []string{"x"}},
		{name: "open",
			queue: map[string]string{"x": "in_progress", "y": "in_progress"},
			kept:  []string{"x", "y"}},
		{name: "done, not merged",
			queue: map[string]string{"x": "in_progress", "done/y": "done"},
			gone:  []string{"y"}, kept: []string{"x"},
			leftover: "branch feat/y not deleted (not merged into main; FLOW-16)"},
		{name: "done, dirty",
			queue: map[string]string{"done/x": "done", "y": "in_progress"},
			dirty: "x", kept: []string{"x", "y"},
			leftover:    "leftover worktree .scratch/x has changes",
			dirtyMarker: "1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			co := cleanupCheckout(t, dir)
			for f, status := range c.queue {
				writeFile(t, co, ".dev/workflow/queue/"+f+".yaml",
					"feature: "+filepath.Base(f)+"\nstatus: "+status+"\n")
			}
			if c.dirty != "" {
				writeFile(t, co, ".scratch/"+c.dirty+"/wip.txt", "wip\n")
			}
			cmd := exec.Command(bash, "-c", run)
			cmd.Dir = co
			out, code := runCode(t, cmd)
			want := "leftover=[" + c.leftover + "] dirty=[" + c.dirtyMarker + "]"
			if code != 0 || strings.TrimSpace(out) != want {
				t.Errorf("exit %d, printed %q, want %q", code, out, want)
			}
			for _, w := range c.gone {
				_, err := os.Stat(filepath.Join(co, ".scratch", w))
				if !errors.Is(err, os.ErrNotExist) {
					t.Errorf(".scratch/%s not removed (%v)", w, err)
				}
			}
			for _, w := range c.kept {
				_, err := os.Stat(filepath.Join(co, ".scratch", w))
				if err != nil {
					t.Errorf(".scratch/%s removed: %v", w, err)
				}
			}
			for _, b := range []string{"x", "y"} {
				err := exec.Command("git", "-C", co, "rev-parse", "-q", "--verify",
					"refs/heads/feat/"+b).Run()
				gone := err != nil
				if want := contains(c.deleted, b); gone != want {
					t.Errorf("feat/%s deleted %v, want %v", b, gone, want)
				}
			}
		})
	}
}

// contains reports whether s holds v.
func contains(s []string, v string) bool {
	for _, e := range s {
		if e == v {
			return true
		}
	}
	return false
}

// cleanupCheckout makes, under dir, a bare origin and a checkout of it on
// main with feat/x pushed and merged into main, feat/y pushed and not
// merged, and worktrees .scratch/x and .scratch/y on them. It returns the
// checkout.
func cleanupCheckout(t *testing.T, dir string) string {
	t.Helper()
	origin, co := filepath.Join(dir, "origin.git"), filepath.Join(dir, "co")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t",
			"GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t",
			"GIT_COMMITTER_EMAIL=t@example.com",
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "--bare", "-b", "main", origin)
	git("clone", "-q", origin, co)
	writeFile(t, co, ".gitignore", ".dev/\n.scratch/\n")
	git("-C", co, "checkout", "-q", "-b", "main")
	git("-C", co, "add", ".gitignore")
	git("-C", co, "commit", "-q", "-m", "main")
	for _, b := range []string{"x", "y"} {
		git("-C", co, "checkout", "-q", "-b", "feat/"+b, "main")
		writeFile(t, co, b+".txt", b+"\n")
		git("-C", co, "add", b+".txt")
		git("-C", co, "commit", "-q", "-m", b)
	}
	git("-C", co, "checkout", "-q", "main")
	git("-C", co, "merge", "-q", "--ff-only", "feat/x")
	git("-C", co, "push", "-q", "origin", "main", "feat/x", "feat/y")
	for _, b := range []string{"x", "y"} {
		git("-C", co, "worktree", "add", "-q", ".scratch/"+b, "feat/"+b)
	}
	return co
}
