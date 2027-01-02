package registry

import (
	"slices"

	"golang.org/x/mod/semver"
)

// ValidVersion reports whether v is a version an entry may have: a semantic
// version, in full, with no build metadata (REG-14).
func ValidVersion(v string) bool {
	return semver.IsValid("v"+v) && semver.Canonical("v"+v) == "v"+v
}

// CompareVersions orders two valid versions by the precedence of Semantic
// Versioning (REG-32): -1 when a is before b, 0 when they are the same, 1 when
// a is after b.
func CompareVersions(a, b string) int { return semver.Compare("v"+a, "v"+b) }

// CountsPreReleases reports whether a client of the version v counts
// pre-release drivers when it looks for the newest one. A released client
// does not (REG-32). One whose version has a pre-release does, and so does one
// that is no release at all, such as the dev of a build from source.
func CountsPreReleases(v string) bool {
	return !ValidVersion(v) || semver.Prerelease("v"+v) != ""
}

// Version is f's entry of exactly the version v for host (REG-33).
func (f *File) Version(v, host string) (Entry, bool) {
	for _, e := range f.Entries {
		if e.Version == v && e.Host == host {
			return e, true
		}
	}
	return Entry{}, false
}

// Newest is f's newest entry for host (REG-32): the one of highest precedence
// that is not withdrawn and speaks one of the versions contract of the driver
// contract, and that is no pre-release unless pre is set.
func (f *File) Newest(host string, contract []int, pre bool) (Entry, bool) {
	var newest Entry
	found := false
	for _, e := range f.Entries {
		if e.Host != host || e.Yanked != "" || !e.Speaks(contract) ||
			(!pre && semver.Prerelease("v"+e.Version) != "") {
			continue
		}
		if !found || CompareVersions(e.Version, newest.Version) > 0 {
			newest, found = e, true
		}
	}
	return newest, found
}

// Speaks reports whether e's driver speaks one of the versions contract of the
// driver contract.
func (e Entry) Speaks(contract []int) bool {
	return slices.ContainsFunc(e.SpecVersion, func(v int) bool {
		return slices.Contains(contract, v)
	})
}
