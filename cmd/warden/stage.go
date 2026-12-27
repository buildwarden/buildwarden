package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/buildwarden/buildwarden/driver"
)

// stageBuild creates the output directory and writes dj there as
// driver.json, then stages the build script in the stage directory of the
// build id, <tmpdir>/warden-stage-<id>/, which is warden's, and records an
// altered input in the output directory (ORCH-02), before any driver work. It
// sets the request's BuildScript, the staged script's absolute path. The
// returned function removes the stage directory.
func stageBuild(req *driver.BuildRequest, id string, dj *driverJSON) (func(), error) {
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating output dir: %w", err)
	}
	if dj != nil {
		if err := dj.write(req.OutputDir); err != nil {
			return nil, fmt.Errorf("writing driver.json: %w", err)
		}
	}
	dir, err := makeStageDir(req.TempDir, id)
	if err != nil {
		return nil, err
	}
	remove := func() { _ = os.RemoveAll(dir) }
	staged, err := driver.StageBuildScript(req, dir)
	if err != nil {
		remove()
		return nil, fmt.Errorf("staging build script: %w", err)
	}
	if err := driver.RecordInputs(req.OutputDir, req, staged); err != nil {
		remove()
		return nil, fmt.Errorf("recording inputs: %w", err)
	}
	req.BuildScript = staged
	return remove, nil
}

// stageDirName is the base name of the stage directory of the build id.
func stageDirName(id string) string { return "warden-stage-" + id }

// stageDir is the stage directory of the build id under tmpdir, the system's
// temporary directory when tmpdir is empty.
func stageDir(tmpdir, id string) string {
	if tmpdir == "" {
		tmpdir = os.TempDir()
	}
	return filepath.Join(tmpdir, stageDirName(id))
}

// makeStageDir creates the stage directory of the build id under tmpdir.
func makeStageDir(tmpdir, id string) (string, error) {
	if tmpdir != "" {
		if err := os.MkdirAll(tmpdir, 0o755); err != nil {
			return "", fmt.Errorf("creating temp dir %s: %w", tmpdir, err)
		}
	}
	dir := stageDir(tmpdir, id)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating stage dir: %w", err)
	}
	return dir, nil
}
