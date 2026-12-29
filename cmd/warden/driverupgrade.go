package main

import (
	"errors"
	"fmt"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/registry"
)

// warden driver refresh, outdated and upgrade: the installed drivers against
// warden's copies of what the registries said. Only refresh reads a registry
// that there is a copy of.

// installedNames are the names of the drivers in the folder.
func (m *driverManager) installedNames() []string {
	return namesIn([]string{m.env.installDir}, m.env.windows)
}

// comparison is an installed driver against what its registry has.
type comparison struct {
	cur installedDriver
	// got is what the registry said, with no File when none was read.
	got registry.Reading
	// newer is the entry to upgrade to, nil when there is none.
	newer *registry.Entry
	// note is why the driver cannot be compared, and is left as it is.
	note string
}

// compare holds the installed driver called name to its registry's copy. The
// error is a registry that failed, or a folder that cannot be read.
func (m *driverManager) compare(name string) (comparison, error) {
	cur, err := m.installed(name)
	c := comparison{cur: cur}
	switch {
	case err != nil:
		return c, err
	case !cur.there:
		return c, m.notInFolder(name, "warden driver install "+name)
	case cur.err != nil:
		c.note = cur.unusable().Error()
		return c, nil
	case !registry.ValidVersion(cur.desc.Version):
		c.note = fmt.Sprintf("%s is not compared: %q is not a semantic version", name,
			cur.desc.Version)
		return c, nil
	}
	got, err := m.owner(name, false)
	var none *noRegistryHasError
	if errors.As(err, &none) {
		c.note = cur.String() + " is not compared: " + err.Error()
		return c, nil
	}
	if err != nil {
		return c, err
	}
	c.got = got
	e, ok := got.File.Newest(m.platform(), []int{contractVersion}, m.pre)
	if ok && registry.CompareVersions(e.Version, cur.desc.Version) > 0 {
		c.newer = &e
	}
	return c, nil
}

const allNewest = "every installed driver is the newest its registry has"

// asRead says how old what a command worked from is, the oldest of cs, and
// nothing when it read no registry's file.
func asRead(cs []comparison) string {
	var oldest time.Time
	for _, c := range cs {
		if at := c.got.At; !at.IsZero() && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
	}
	if oldest.IsZero() {
		return ""
	}
	return "as read on " + oldest.Local().Format("2006-01-02 15:04") +
		": warden driver refresh reads the registries again"
}

func (m *driverManager) noneInstalled() string {
	return "no driver is installed in " + driver.EscapeOutside(m.env.installDir)
}

// upgrade installs the newest entry of each of names, or of every installed
// driver, that is newer than what is installed. The first that fails stops,
// and those before it stay.
func (m *driverManager) upgrade(names []string) error {
	if len(names) == 0 {
		if names = m.installedNames(); len(names) == 0 {
			log.Info(m.noneInstalled())
			return nil
		}
	}
	var cs []comparison
	for _, n := range names {
		c, err := m.compare(n)
		if err != nil {
			return err
		}
		cs = append(cs, c)
		switch {
		case c.note != "":
			log.Info(driver.EscapeOutside(c.note + "; it is left as it is"))
		case c.newer == nil:
			log.Info(c.cur.String() + " is the newest that " +
				c.got.Registry.String() + " has for this warden")
		default:
			if _, err := m.place(c.got.Registry, *c.newer,
				driverRequest{n, c.newer.Version}, false); err != nil {
				return err
			}
		}
	}
	if read := asRead(cs); read != "" {
		log.Info(read)
	}
	return nil
}
