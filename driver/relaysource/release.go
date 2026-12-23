package relaysource

import (
	"context"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"fmt"
	"os"
	"sort"
	"sync"

	"github.com/buildwarden/buildwarden/driver"
)

// Release is what a source's release carries, as a resolver reads it: its
// shapes and its binaries by platform, the digests it states for their
// files (information, never a check by themselves), and the digest of its
// manifest or of its single binary. It is read from the source the operator
// configured (relay_source), or the driver's default source, and from no
// other (GLOBAL-10).
type Release interface {
	// Source is the source as it was configured, for messages.
	Source() string
	// SingleBinary reports whether the source is a single binary file,
	// which has no manifest.
	SingleBinary() bool
	// Shape reports what the release carries of the shape s for an
	// environment of the architecture arch, and false when it does not
	// carry it for that architecture.
	Shape(s Shape, arch string) (ShapeEntry, bool)
	// Binary reports the release's binary for the platform goos/goarch,
	// and false when it carries none.
	Binary(goos, goarch string) (RelayFile, bool)
	// Digest is the SHA-256 digest of the release's manifest, or of its
	// single binary, as the source gives it: a check's input when the
	// operator asks for one (CheckSHA256), and a cache key otherwise.
	Digest() (string, error)
}

// ShapeEntry is what a release carries of a shape: its files by role, and
// the reference of its image where it is published as one.
type ShapeEntry struct {
	Files map[RelayRole]RelayFile
	Image string
}

// ReleaseSource is a kind of source a release is read from: an https URL, a
// local directory, a manifest or a single binary file, or an integrator's
// own. A driver or an integrator adds a kind of source by implementing it;
// the driver contract does not change (relay_source).
type ReleaseSource interface {
	Release(ctx context.Context) (Release, error)
}

// SingleBinary is the release of a single-binary source: the relay binary
// at path, configured as source. It states no platform, so its executable
// header is read for one, its format (ELF, Mach-O or PE) for the operating
// system and its machine for the architecture, and nothing is assumed from
// the file's name or the operator's list. A header that cannot be read is a
// FixableError naming the file and the source. It carries that binary for
// that platform only, and no shape.
func SingleBinary(path, source string) (Release, error) {
	goos, goarch, err := headerPlatform(path)
	if err != nil {
		return nil, driver.Fixable(
			"name a relay executable as relay_source, "+
				"or a release's directory or manifest",
			"the relay binary %s (from %s) has no executable header "+
				"this driver can read: %v",
			path,
			source,
			err,
		)
	}
	return &singleBinary{path: path, source: source, goos: goos, goarch: goarch}, nil
}

type singleBinary struct {
	path, source string
	goos, goarch string
	once         sync.Once
	digest       string
	digestErr    error
}

func (s *singleBinary) Source() string     { return s.source }
func (s *singleBinary) SingleBinary() bool { return true }

func (s *singleBinary) Shape(Shape, string) (ShapeEntry, bool) { return ShapeEntry{}, false }

func (s *singleBinary) Binary(goos, goarch string) (RelayFile, bool) {
	if goos != s.goos || goarch != s.goarch {
		return RelayFile{}, false
	}
	return RelayFile{Path: s.path}, true
}

// Digest hashes the binary once, when it is first asked for: resolving an
// entry reads only the header.
func (s *singleBinary) Digest() (string, error) {
	s.once.Do(func() { s.digest, _, s.digestErr = fileSHA256(s.path) })
	return s.digest, s.digestErr
}

// headerPlatform reads the platform an executable's header states, as Go
// names it. An ELF file is Linux's only when its EI_OSABI says so or says
// nothing (ELFOSABI_NONE, which Linux executables, Go's among them, carry);
// one that names another operating system is a header it cannot read.
func headerPlatform(path string) (goos, goarch string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	if e, err := elf.NewFile(f); err == nil {
		if e.OSABI != elf.ELFOSABI_NONE && e.OSABI != elf.ELFOSABI_LINUX {
			return "", "", fmt.Errorf(
				"an ELF executable for the operating system %v, "+
					"which is not Linux and no binary entry names",
				e.OSABI,
			)
		}
		switch e.Machine {
		case elf.EM_X86_64:
			return "linux", "amd64", nil
		case elf.EM_AARCH64:
			return "linux", "arm64", nil
		}
		return "", "", fmt.Errorf(
			"an ELF executable for the machine %v, which no binary entry names",
			e.Machine,
		)
	}
	if m, err := macho.NewFile(f); err == nil {
		switch m.Cpu {
		case macho.CpuAmd64:
			return "darwin", "amd64", nil
		case macho.CpuArm64:
			return "darwin", "arm64", nil
		}
		return "", "", fmt.Errorf(
			"a Mach-O executable for the CPU %v, which no binary entry names",
			m.Cpu,
		)
	}
	if p, err := pe.NewFile(f); err == nil {
		switch p.Machine {
		case pe.IMAGE_FILE_MACHINE_AMD64:
			return "windows", "amd64", nil
		case pe.IMAGE_FILE_MACHINE_ARM64:
			return "windows", "arm64", nil
		}
		return "", "", fmt.Errorf(
			"a PE executable for the machine %#x, which no binary entry names",
			p.Machine,
		)
	}
	return "", "", fmt.Errorf("not an ELF, Mach-O or PE executable")
}

// sortedRoles are the roles of files in a fixed order, for messages that
// name the first of them.
func sortedRoles(files map[RelayRole]RelayFile) []RelayRole {
	roles := make([]RelayRole, 0, len(files))
	for r := range files {
		roles = append(roles, r)
	}
	sort.Slice(roles, func(i, j int) bool { return roles[i] < roles[j] })
	return roles
}
