package hostroots

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver/internal/wholefile"
)

// Where a Windows certificate was read, as messages name it.
const (
	fromStore    = "the user's ROOT store"
	fromFullList = "Windows' full list"
)

// winCert is a certificate of a Windows store, with the properties the store
// itself holds for it.
type winCert struct {
	der   []byte
	props props
}

// winHost is what a Windows host says of its roots; read_windows.go reads
// it.
type winHost struct {
	// store is the user's ROOT store, which includes the machine's, and
	// disallowed the user's Disallowed store.
	store, disallowed []winCert
	// authRoot is Windows' list of the roots it knows (EncodedCtl), and
	// disallowedList its list of the certificates it disallows
	// (DisallowedCertEncodedCtl). Either is nil when Windows has none yet.
	authRoot, disallowedList []byte
	// updatesOff is DisableRootAutoUpdate, the policy that turns Windows'
	// own updating of its roots off.
	updatesOff bool
	// disallowedHashes are the hashes a list of disallowed certificates can
	// name a certificate by, as Windows gives them.
	disallowedHashes func(der []byte) ([][]byte, error)
	// fullList downloads the certificates of Windows' full list. Windows
	// installs many of its roots only when a program first meets one, so
	// the store alone is not what it trusts.
	fullList func() ([][]byte, error)
}

// roots are the host's roots that Windows trusts for TLS without a
// condition: those of the store and of the full list, each held to the lists
// as they are now, so that a root Windows stops trusting is gone from the
// next build after Windows updates them. Where one of the lists is not there,
// unchecked decides; one that is there and cannot be read is always an error.
func (h *winHost) roots(cacheDir string, unchecked Unchecked, now time.Time) (*Roots, error) {
	j, err := h.judge(now)
	if err != nil {
		return nil, err
	}
	b := newBuilder(now)
	if missing := h.missingLists(); len(missing) > 0 {
		if unchecked == StopUnchecked {
			return nil, &UncheckedError{Missing: missing}
		}
		b.Warnings = append(b.Warnings, h.uncheckedWarning(missing))
	}
	// The store is a collection of several, the user's and the machine's among
	// them, and gives a certificate once for each that holds it, with that
	// one's properties. It is sent once, and a limit on any copy counts.
	copies := map[string][]props{}
	for _, c := range h.store {
		copies[string(c.der)] = append(copies[string(c.der)], c.props)
	}
	for i, c := range h.store {
		b.add(c.der, fromStore, fmt.Sprintf("certificate %d there", i+1),
			func(der []byte, _ *x509.Certificate) string {
				// What the store holds for it counts too: it is where a
				// user or an administrator limits a root.
				for _, p := range copies[string(der)] {
					if why := p.limit(now); why != "" {
						return why
					}
				}
				return j.refuse(der, false)
			})
	}
	full, err := h.full(b, cacheDir)
	if err != nil {
		b.Warnings = append(b.Warnings, fmt.Sprintf("warning: Windows' full list of "+
			"roots cannot be read (%v): only the installed CA certificates are sent",
			err))
	}
	for i, der := range full {
		b.add(der, fromFullList, fmt.Sprintf("certificate %d there", i+1),
			func(der []byte, _ *x509.Certificate) string {
				return j.refuse(der, true)
			})
	}
	return &b.Roots, nil
}

// missingLists names the lists its roots are held to that this Windows has no
// copy of. That happens where it never fetched them: offline, or with root
// updating turned off from the start.
func (h *winHost) missingLists() []string {
	var missing []string
	if h.authRoot == nil {
		missing = append(missing, "Windows' list of roots (EncodedCtl)")
	}
	if h.disallowedList == nil {
		missing = append(missing, "Windows' list of disallowed certificates "+
			"(DisallowedCertEncodedCtl)")
	}
	return missing
}

// uncheckedWarning is the line of each build that goes on without missing.
func (h *winHost) uncheckedWarning(missing []string) string {
	which := "they"
	if h.authRoot == nil {
		which = "the installed ones" // full gives none without that list
	}
	return fmt.Sprintf("warning: the host's CA certificates could not be checked against "+
		"%s, which this host does not have: %s are sent without that check",
		strings.Join(missing, " and "), which)
}

// full is the certificates of the full list, or none where the host's
// policy turns root updates off, which a note says, and where Windows has no
// list of roots to hold them to, which uncheckedWarning says.
func (h *winHost) full(b *builder, cacheDir string) ([][]byte, error) {
	if h.updatesOff {
		b.Notes = append(b.Notes, "Windows' root updates are turned off "+
			"(DisableRootAutoUpdate): only the installed CA certificates are sent")
		return nil, nil
	}
	if h.authRoot == nil {
		return nil, nil
	}
	return h.cachedFullList(cacheDir)
}

// cachedFullList downloads the full list's certificates once for each list
// Windows has, keeping them in <cacheDir>/windows-roots/ under the list's
// digest. Only certificates are kept, never a verdict on one.
func (h *winHost) cachedFullList(cacheDir string) ([][]byte, error) {
	dir := filepath.Join(cacheDir, "windows-roots")
	sum := sha256.Sum256(h.authRoot)
	name := hex.EncodeToString(sum[:]) + ".pem"
	path := filepath.Join(dir, name)
	if data, err := os.ReadFile(path); err == nil {
		if ders, _ := pemCertificates(data); len(ders) > 0 {
			return ders, nil
		}
	}
	ders, err := h.fullList()
	if err != nil {
		return nil, err
	}
	if len(ders) == 0 {
		return nil, fmt.Errorf("it came back empty")
	}
	var bundle []byte
	for _, der := range ders {
		bundle = append(bundle, encodePEM(der)...)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := wholefile.Write(path, 0o644, func(w io.Writer) error {
		_, err := w.Write(bundle)
		return err
	}); err != nil {
		return nil, err
	}
	// Another list's certificates are of no more use.
	old, _ := filepath.Glob(filepath.Join(dir, "*.pem"))
	for _, p := range old {
		if filepath.Base(p) != name {
			_ = os.Remove(p)
		}
	}
	return ders, nil
}

// winJudge holds a certificate to Windows' own lists.
type winJudge struct {
	now        time.Time
	known      map[string]props // by SHA-1 thumbprint
	disallowed map[string]bool  // by either of its disallowed hashes
	distrusted map[string]bool  // the Disallowed store, by SHA-1 thumbprint
	hashes     func(der []byte) ([][]byte, error)
}

func (h *winHost) judge(now time.Time) (*winJudge, error) {
	j := &winJudge{now: now, disallowed: map[string]bool{}, distrusted: map[string]bool{},
		hashes: h.disallowedHashes}
	// A list that is there and cannot be read stops the build: a root it
	// withdraws would be sent.
	if h.authRoot != nil {
		l, err := parseTrustList(h.authRoot, oidSHA1)
		if err != nil {
			return nil, fmt.Errorf("the list of Windows' roots (EncodedCtl): %w", err)
		}
		j.known = l.entries
	}
	if h.disallowedList != nil {
		l, err := parseTrustList(h.disallowedList, oidDisallowedHash)
		if err != nil {
			return nil, fmt.Errorf("the list of what Windows disallows "+
				"(DisallowedCertEncodedCtl): %w", err)
		}
		for id := range l.entries {
			j.disallowed[id] = true
		}
	}
	for _, c := range h.disallowed {
		j.distrusted[thumbprint(c.der)] = true
		sums, err := h.disallowedHashes(c.der)
		if err != nil {
			return nil, fmt.Errorf("a certificate in the Disallowed store: %w", err)
		}
		for _, sum := range sums {
			j.disallowed[hex.EncodeToString(sum)] = true
		}
	}
	return j, nil
}

// refuse says why Windows does not trust der for TLS without a condition,
// or "". One that Windows' list has no entry for is refused when mustKnow is
// set.
func (j *winJudge) refuse(der []byte, mustKnow bool) string {
	sums, err := j.hashes(der)
	if err != nil {
		return "whether Windows disallows it cannot be told: " + err.Error()
	}
	id := thumbprint(der)
	bad := j.distrusted[id]
	for _, sum := range sums {
		bad = bad || j.disallowed[hex.EncodeToString(sum)]
	}
	if bad {
		return "Windows disallows it"
	}
	entry, ok := j.known[strings.ToLower(id)]
	if !ok && mustKnow {
		return "Windows' list of roots has no entry for it"
	}
	return entry.limit(j.now)
}
