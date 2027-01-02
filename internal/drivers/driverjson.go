package drivers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/buildwarden/buildwarden/driver"
)

// JSON is <output>/driver.json: which driver ran a build, where it was
// found, and the copies its lookup passed over. It is unsigned and not part
// of the ledger.
type JSON struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Contract int    `json:"contract"`
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Found    string `json:"found"`
	Shadowed []Copy `json:"shadowed"`
	// InstalledFrom is on the build that downloaded the driver alone.
	InstalledFrom *InstalledFrom `json:"installed_from,omitempty"`
}

// NewJSON is the driver.json of a build of s.
func NewJSON(s *Selected) (*JSON, error) {
	dj := &JSON{Name: s.Name(), Version: s.Bin.Desc.Version, Contract: s.Bin.Contract,
		Path: s.Found.Path, Found: s.Found.Found,
		Shadowed: append([]Copy{}, s.Found.Shadowed...), InstalledFrom: s.fetched}
	sum, err := FileSHA256(s.Found.Path)
	if err != nil {
		return nil, fmt.Errorf("the digest of driver %s: %w",
			driver.EscapeOutside(s.Found.Path), err)
	}
	dj.SHA256 = sum
	return dj, nil
}

// Write writes driver.json into the output directory dir.
func (dj *JSON) Write(dir string) error {
	data, err := json.MarshalIndent(dj, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "driver.json"), append(data, '\n'), 0o644)
}

// FileSHA256 is the hex SHA-256 digest of the file at path.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
