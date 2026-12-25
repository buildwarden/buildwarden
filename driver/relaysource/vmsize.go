package relaysource

import (
	"fmt"
	"runtime"

	"github.com/buildwarden/buildwarden/driver"
)

// VMSize is the size of the virtual machine a driver runs its relay in.
type VMSize struct {
	// MemoryMiB is its memory in mebibytes, or 0 when neither the
	// configuration nor a relay has given it yet (VMSizeRequest.Relay).
	MemoryMiB int
	CPUs      int
}

// VMSetting is relay_memory_mb or relay_cpus as the driver read it. The zero
// value is a key nobody set.
type VMSetting struct {
	Set   bool
	Value int
	// Where is the place that set it, as driver.Settings' Source gives it:
	// "/etc/warden.toml [driver] relay_cpus".
	Where string
}

// VMLimit is the most a host or its hypervisor can give a virtual machine.
type VMLimit struct {
	Max int
	// By says what sets it, and ends the clause "the 32 CPUs that ...":
	// "this host has".
	By string
}

// VMSizeRequest is what CheckVMSize decides the relay VM's size from.
type VMSizeRequest struct {
	// Driver is the driver's name, for the fixes that name its table.
	Driver string
	// Memory is relay_memory_mb, and CPUs relay_cpus.
	Memory, CPUs VMSetting
	// MaxMemory, in mebibytes, and MaxCPUs are the limits the driver knows;
	// nil is none.
	MaxMemory, MaxCPUs *VMLimit
	// Relay is the relay the build runs, as Get returned it; nil before it
	// was got, as in the probe of run and in doctor.
	Relay *Relay
}

// CheckVMSize is the size of the relay's virtual machine: what the
// configuration sets, or, unset, the memory the relay's release states and
// the default number of CPUs, which is one rule for every driver (defaultCPUs).
// A driver calls it before it does any work, without a relay, and again
// with the relay, before it starts anything.
//
// A value below its floor (the release's figure, and 1 CPU) or above a limit
// is refused with a FixableError and never raised or lowered, a default
// included (DRV-86). Without a relay, a memory that is not set is not judged
// and is 0 in the result, and one that is set is held to no release's
// figure.
func CheckVMSize(q VMSizeRequest) (VMSize, error) {
	cpus, err := q.cpus(runtime.NumCPU())
	if err != nil {
		return VMSize{}, err
	}
	memory, err := q.memory()
	if err != nil {
		return VMSize{}, err
	}
	return VMSize{MemoryMiB: memory, CPUs: cpus}, nil
}

// CheckVMCPUs refuses a relay_cpus below its floor of 1 (DRV-C16). where is
// the place that set it, as VMSetting's is.
func CheckVMCPUs(value int, where string) error {
	if value >= 1 {
		return nil
	}
	return driver.Fixable("set it to 1 or more, or remove it for the default",
		"%s: %d is below the floor of 1, the fewest CPUs a relay VM runs with",
		where, value)
}

// CheckVMMemory refuses a relay_memory_mb below 1, which no release's figure
// is (DRV-C16). where is the place that set it, as VMSetting's is.
func CheckVMMemory(value int, where string) error {
	if value >= 1 {
		return nil
	}
	return driver.Fixable("set it to at least what the relay release states, or "+
		"remove it to use that",
		"%s: %d is no amount of memory: it is in MiB, and at least what the relay "+
			"release states", where, value)
}

// defaultCPUs is relay_cpus' default on a host with this many CPUs: 4, or
// half of them, rounded up, whichever is lower.
func defaultCPUs(host int) int { return min(4, (host+1)/2) }

// cpus is the relay VM's CPUs. host is how many this host has: the logical
// processors its system reports to this process, which runtime.NumCPU gives
// as 1 where it cannot count them.
func (q VMSizeRequest) cpus(host int) (int, error) {
	limit := q.MaxCPUs
	if q.CPUs.Set {
		if err := CheckVMCPUs(q.CPUs.Value, q.CPUs.Where); err != nil {
			return 0, err
		}
		return q.CPUs.Value, q.CPUs.within(limit, "CPUs")
	}
	n := defaultCPUs(host)
	if limit != nil && n > limit.Max {
		return 0, driver.Fixable(
			fmt.Sprintf("set [driver.%s] relay_cpus to %d", q.Driver, limit.Max),
			"the default of %d relay CPUs is more than the %d that %s",
			n, limit.Max, limit.By)
	}
	return n, nil
}

// memory is the relay VM's memory. The release's figure is judged against
// the limit before the set value is: a host that cannot give the figure is
// not helped by another value.
func (q VMSizeRequest) memory() (int, error) {
	if q.Memory.Set {
		if err := CheckVMMemory(q.Memory.Value, q.Memory.Where); err != nil {
			return 0, err
		}
	}
	if q.Relay == nil {
		return q.Memory.Value, q.Memory.within(q.MaxMemory, "MiB")
	}
	r := q.Relay
	floor := r.MemoryMiB
	if !q.Memory.Set && floor == 0 {
		return 0, driver.Fixable(
			fmt.Sprintf("set [driver.%s] relay_memory_mb to the MiB that relay needs",
				q.Driver),
			"the relay release from %s states no memory for %s, and "+
				"relay_memory_mb is not set", r.Origin, r.Entry)
	}
	if q.Memory.Set && q.Memory.Value < floor {
		return 0, driver.Fixable(
			fmt.Sprintf("set it to %d or more, or remove it to use %d", floor, floor),
			"%s: %d MiB is below the floor of %d MiB, which %s states for %s",
			q.Memory.Where, q.Memory.Value, floor, r.release(), r.Entry)
	}
	if limit := q.MaxMemory; limit != nil && floor > limit.Max {
		return 0, driver.Fixable(
			"use a host that has the memory, or set relay_source to a release "+
				"that needs less",
			"%s states %d MiB for %s, more than the %d MiB that %s",
			r.release(), floor, r.Entry, limit.Max, limit.By)
	}
	if !q.Memory.Set {
		return floor, nil
	}
	return q.Memory.Value, q.Memory.within(q.MaxMemory, "MiB")
}

// within refuses a value that was set above limit; unit is what it counts.
func (s VMSetting) within(limit *VMLimit, unit string) error {
	if !s.Set || limit == nil || s.Value <= limit.Max {
		return nil
	}
	return driver.Fixable(fmt.Sprintf("set it to %d or less", limit.Max),
		"%s: %d is more than the %d %s that %s", s.Where, s.Value, limit.Max, unit,
		limit.By)
}

// release is the relay's release as a message names it. One with no version,
// a single binary, is named by its source alone.
func (r *Relay) release() string {
	if r.Version == "" {
		return "the relay release from " + r.Origin
	}
	return "the relay release " + driver.EscapeOutside(r.Version) + " from " + r.Origin
}
