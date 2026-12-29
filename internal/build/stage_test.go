package build

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// The script is staged in warden's own stage directory under the build's
// tmpdir, named for the build, as given and not recorded as an altered input,
// and the returned function removes it (ORCH-02, BOOT-04).
func TestStageBuildDirectory(t *testing.T) {
	ctx, tmp := t.TempDir(), t.TempDir()
	own := wardentest.Write(t, ctx, "own.sh", "echo own\n")
	req := &driver.BuildRequest{ContextDir: ctx, Script: own,
		OutputDir: filepath.Join(t.TempDir(), "out"), TempDir: tmp}
	unstage, err := stageBuild(req, "k3v9x2ab", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(req.BuildScript)
	if filepath.Dir(dir) != tmp ||
		!regexp.MustCompile(`^warden-stage-k3v9x2ab$`).MatchString(filepath.Base(dir)) {
		t.Errorf("staged at %s, want %s/warden-stage-<id>/", req.BuildScript, tmp)
	}
	if got, _ := os.ReadFile(req.BuildScript); string(got) != "echo own\n" {
		t.Errorf("staged script = %q, want the --script's", got)
	}
	if _, err := os.Stat(filepath.Join(req.OutputDir, "inputs")); !os.IsNotExist(err) {
		t.Errorf("a script run as given was recorded: %v", err)
	}
	unstage()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("stage directory left behind: %v", err)
	}
}
