package drivers

import (
	"errors"
	"fmt"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/console"
	"github.com/buildwarden/buildwarden/internal/drivers/registry"
)

// warden driver refresh, outdated and upgrade: the installed drivers against
// warden's copies of what the registries said. Only refresh reads a registry
// that there is a copy of.

// InstalledNames are the names of the drivers in the folder.
func (m *Manager) InstalledNames() []string {
	return namesIn([]string{m.Env.InstallDir}, m.Env.Windows)
}

// Comparison is an installed driver against what its registry has.
type Comparison struct {
	Installed installedDriver
	// Got is what the registry said, with no File when none was read.
	Got registry.Reading
	// Newer is the entry to upgrade to, nil when there is none.
	Newer *registry.Entry
	// Note is why the driver cannot be compared, and is left as it is.
	Note string
}

// Compare holds the installed driver called name to its registry's copy. The
// error is a registry that failed, or a folder that cannot be read.
func (m *Manager) Compare(name string) (Comparison, error) {
	cur, err := m.installed(name)
	c := Comparison{Installed: cur}
	switch {
	case err != nil:
		return c, err
	case !cur.there:
		return c, m.NotInFolder(name, "warden driver install "+name)
	case cur.err != nil:
		c.Note = cur.unusable().Error()
		return c, nil
	case !registry.ValidVersion(cur.Desc.Version):
		c.Note = fmt.Sprintf("%s is not compared: %q is not a semantic version", name,
			cur.Desc.Version)
		return c, nil
	}
	got, err := m.Owner(name, false)
	var none *NoRegistryHasError
	if errors.As(err, &none) {
		c.Note = cur.String() + " is not compared: " + err.Error()
		return c, nil
	}
	if err != nil {
		return c, err
	}
	c.Got = got
	e, ok := got.File.Newest(m.platform(), []int{ContractVersion}, m.pre)
	if ok && registry.CompareVersions(e.Version, cur.Desc.Version) > 0 {
		c.Newer = &e
	}
	return c, nil
}

// AllNewest is what driver outdated says when it has nothing to list.
const AllNewest = "every installed driver is the newest its registry has"

// AsRead says how old what a command worked from is, the oldest of cs, and
// nothing when it read no registry's file.
func AsRead(cs []Comparison) string {
	var oldest time.Time
	for _, c := range cs {
		if at := c.Got.At; !at.IsZero() && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
	}
	if oldest.IsZero() {
		return ""
	}
	return "as read on " + oldest.Local().Format("2006-01-02 15:04") +
		": warden driver refresh reads the registries again"
}

// NoneInstalled says that the folder has no driver.
func (m *Manager) NoneInstalled() string {
	return "no driver is installed in " + driver.EscapeOutside(m.Env.InstallDir)
}

// Upgrade installs the newest entry of each of names, or of every installed
// driver, that is newer than what is installed. The first that fails stops,
// and those before it stay.
func (m *Manager) Upgrade(names []string) error {
	if len(names) == 0 {
		if names = m.InstalledNames(); len(names) == 0 {
			console.Log.Info(m.NoneInstalled())
			return nil
		}
	}
	var cs []Comparison
	for _, n := range names {
		c, err := m.Compare(n)
		if err != nil {
			return err
		}
		cs = append(cs, c)
		switch {
		case c.Note != "":
			console.Log.Info(driver.EscapeOutside(c.Note + "; it is left as it is"))
		case c.Newer == nil:
			console.Log.Info(c.Installed.String() + " is the newest that " +
				c.Got.Registry.String() + " has for this warden")
		default:
			if _, err := m.Place(c.Got.Registry, *c.Newer,
				Request{n, c.Newer.Version}, false); err != nil {
				return err
			}
		}
	}
	if read := AsRead(cs); read != "" {
		console.Log.Info(read)
	}
	return nil
}
