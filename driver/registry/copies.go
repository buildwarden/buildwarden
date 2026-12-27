package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver/internal/wholefile"
)

// Copies are warden's copies of the files it read from registries, in the
// directory Dir (REG-37). A copy says what a registry had when it was read:
// also that it did not have a name.
type Copies struct{ Dir string }

// Reading is what one registry said of a driver, and when.
type Reading struct {
	Registry Registry
	File     *File // nil when the registry did not have the name
	At       time.Time
}

// copied is the form of a copy.
type copied struct {
	ReadAt time.Time       `json:"read_at"`
	Absent bool            `json:"absent,omitempty"`
	File   json.RawMessage `json:"file,omitempty"`
}

// of is the directory of the copies of r's files. It is known by the digest of
// r's base, and by its base nowhere in it: that can hold a mistyped password
// (ParseList). String is no name for it, as "registry 2" is another registry
// when the list changes.
func (c Copies) of(r Registry) string {
	sum := sha256.Sum256([]byte(r.base()))
	return filepath.Join(c.Dir, hex.EncodeToString(sum[:]))
}

// Read reads what r says of the driver called name, from r itself, and keeps a
// copy. A failed read leaves the copy that was there. saved is why the copy
// could not be kept, which is no failure of the read.
func (c Copies) Read(ctx context.Context, r Registry, name string) (got Reading,
	saved, err error) {
	f, data, err := r.read(ctx, name)
	if err != nil {
		return Reading{}, nil, err
	}
	got = Reading{Registry: r, File: f, At: time.Now().UTC().Truncate(time.Second)}
	return got, c.keep(got, name, data), nil
}

func (c Copies) keep(got Reading, name string, data []byte) error {
	text, err := json.Marshal(copied{ReadAt: got.At, Absent: got.File == nil,
		File: data})
	if err != nil {
		return err
	}
	dir := c.of(got.Registry)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return wholefile.Write(filepath.Join(dir, name+".json"), 0o600, func(w io.Writer) error {
		_, err := w.Write(text)
		return err
	})
}

// Kept is the copy of what r said of the driver called name. ok is false when
// there is none, or none that can be read: the registry has to be asked then.
func (c Copies) Kept(r Registry, name string) (got Reading, ok bool) {
	data, err := os.ReadFile(filepath.Join(c.of(r), name+".json"))
	if err != nil {
		return Reading{}, false
	}
	var k copied
	if json.Unmarshal(data, &k) != nil || k.ReadAt.IsZero() {
		return Reading{}, false
	}
	got = Reading{Registry: r, At: k.ReadAt}
	if k.Absent {
		return got, true
	}
	got.File, err = parseFile(name, k.File)
	return got, err == nil
}

// Names are the drivers there is a copy for of r's files.
func (c Copies) Names(r Registry) []string {
	entries, err := os.ReadDir(c.of(r))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".json"); ok {
			names = append(names, name)
		}
	}
	return names
}
