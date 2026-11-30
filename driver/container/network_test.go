package container

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// fakeNetworks is an in-memory network store in place of the runtime calls
// of network.go. Its create refuses a subnet that overlaps a network it has,
// unless skip says otherwise, as finch's create does in a race; its inspect
// fails as a whole when a name it is given is gone, as docker's does.
type fakeNetworks struct {
	mu   sync.Mutex
	nets []fakeNet
	// deferRm leaves a removed network listed until the next inspect, which
	// drops it, so that a removal lands between a listing and its inspect.
	deferRm bool

	skip      func(name, cidr string) bool
	refuse    func(cidr string) bool
	list      func() ([]string, error)
	output    string
	rmErr     error
	onCreate  func(name, cidr string)
	afterList func(n int)
	onInspect func(n int)

	lists    int
	inspects int
	tmpls    []string
	removed  []string
	pauses   []time.Duration
}

var errPoolOverlaps = errors.New("pool overlaps with other one on this address space")

type fakeNet struct {
	name string
	cidr *net.IPNet
	gone bool // removed under deferRm, not yet dropped
}

// install puts f in place of the runtime calls until the test ends.
func (f *fakeNetworks) install(t *testing.T) {
	t.Helper()
	create, rm, names, inspect, pause :=
		networkCreate, networkRm, networkNames, networkInspect, yieldPause
	t.Cleanup(func() {
		networkCreate, networkRm, networkNames, networkInspect, yieldPause =
			create, rm, names, inspect, pause
	})
	networkCreate = f.create
	networkRm = f.rm
	networkNames = f.names
	networkInspect = f.inspect
	yieldPause = f.pause
}

// add puts a network on cidr in the store, as another build or the host's
// own networks would.
func (f *fakeNetworks) add(name, cidr string) {
	_, n, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nets = append(f.nets, fakeNet{name: name, cidr: n})
}

// drop removes a network at once, as a teardown or warden clean would.
func (f *fakeNetworks) drop(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nets = slices.DeleteFunc(f.nets, func(n fakeNet) bool { return n.name == name })
}

func (f *fakeNetworks) has(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.nets, func(n fakeNet) bool {
		return n.name == name && !n.gone
	})
}

func (f *fakeNetworks) create(cidr, name string) error {
	_, own, err := net.ParseCIDR(cidr)
	if err != nil {
		return err
	}
	f.mu.Lock()
	if f.refuse != nil && f.refuse(cidr) {
		f.mu.Unlock()
		return errPoolOverlaps
	}
	if f.skip == nil || !f.skip(name, cidr) {
		for _, n := range f.nets {
			if overlaps(own, n.cidr) {
				f.mu.Unlock()
				return errPoolOverlaps
			}
		}
	}
	f.nets = append(f.nets, fakeNet{name: name, cidr: own})
	f.mu.Unlock()
	if f.onCreate != nil {
		f.onCreate(name, cidr)
	}
	return nil
}

func (f *fakeNetworks) rm(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rmErr != nil {
		return f.rmErr
	}
	f.removed = append(f.removed, name)
	if f.deferRm {
		for i := range f.nets {
			if f.nets[i].name == name {
				f.nets[i].gone = true
			}
		}
		return nil
	}
	f.nets = slices.DeleteFunc(f.nets, func(n fakeNet) bool { return n.name == name })
	return nil
}

func (f *fakeNetworks) names() ([]string, error) {
	f.mu.Lock()
	f.lists++
	n := f.lists
	var names []string
	var err error
	if f.list != nil {
		names, err = f.list()
	} else {
		for _, net := range f.nets {
			names = append(names, net.name)
		}
	}
	f.mu.Unlock()
	if f.afterList != nil {
		f.afterList(n)
	}
	return names, err
}

func (f *fakeNetworks) inspect(tmpl string, names []string) (string, error) {
	f.mu.Lock()
	f.inspects++
	n := f.inspects
	f.tmpls = append(f.tmpls, tmpl)
	f.nets = slices.DeleteFunc(f.nets, func(n fakeNet) bool { return n.gone })
	var out strings.Builder
	var missing []string
	for _, name := range names {
		i := slices.IndexFunc(f.nets, func(n fakeNet) bool { return n.name == name })
		if i < 0 {
			missing = append(missing, name)
			continue
		}
		fmt.Fprintf(&out, "%s %s \n", name, f.nets[i].cidr)
	}
	output := f.output
	f.mu.Unlock()
	if f.onInspect != nil {
		f.onInspect(n)
	}
	if len(missing) > 0 {
		// docker prints the networks it found and fails on the first missing.
		return out.String(), fmt.Errorf("exit status 1: Error response from daemon: "+
			"network %s not found", missing[0])
	}
	if output != "" {
		return output, nil
	}
	return out.String(), nil
}

func (f *fakeNetworks) pause(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pauses = append(f.pauses, d)
}

// block is the CIDR of the i-th /29 of the address range.
func block(i int) string {
	return fmt.Sprintf("%s.%d/29", driver.WardenBaseNet, 8*i)
}

func lines(w *bytes.Buffer, substr string) int {
	return strings.Count(w.String(), substr)
}

const yieldLine = "; trying the next /29\n"

// With no other network on its subnet a build keeps the first block,
// through the host lock, and prints nothing.
func TestAllocateNetworkNoOverlap(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	t.Setenv("LocalAppData", cache)
	f := &fakeNetworks{}
	f.add("bridge", "172.17.0.0/16")
	f.install(t)
	var w bytes.Buffer
	sub, err := allocateNetwork("docker", "warden-a", &w)
	if err != nil {
		t.Fatal(err)
	}
	want := subnet{CIDR: block(0), RelayIP: driver.WardenBaseNet + ".2",
		BuildIP: driver.WardenBaseNet + ".3"}
	if sub != want || w.Len() != 0 || !f.has("warden-a") {
		t.Errorf("allocateNetwork = %+v, printed %q, kept %v; want %+v, nothing, kept",
			sub, w.String(), f.has("warden-a"), want)
	}
}

// Decision 1's interleaving: A creates, B creates the same block, A reads
// the networks, sees B and yields to the next block; B reads after A's
// removal and keeps the first.
func TestScanBlocksInterleaved(t *testing.T) {
	f := &fakeNetworks{skip: func(name, cidr string) bool {
		return name == "warden-b"
	}}
	toA, toB := make(chan struct{}), make(chan struct{})
	type result struct {
		sub subnet
		err error
	}
	resB := make(chan result)
	var wA, wB bytes.Buffer
	f.onCreate = func(name, cidr string) {
		switch {
		case name == "warden-a" && cidr == block(0):
			go func() {
				sub, err := scanBlocks("docker", "warden-b", &wB)
				resB <- result{sub, err}
			}()
			<-toA
		case name == "warden-b":
			toA <- struct{}{}
			<-toB
		}
	}
	f.install(t)
	subA, err := scanBlocks("docker", "warden-a", &wA)
	if err != nil {
		t.Fatal(err)
	}
	close(toB)
	b := <-resB
	if b.err != nil {
		t.Fatal(b.err)
	}
	if subA.CIDR != block(1) || b.sub.CIDR != block(0) {
		t.Errorf("A kept %s and B %s; want %s and %s",
			subA.CIDR, b.sub.CIDR, block(1), block(0))
	}
	want := "[warden] network " + block(0) + " was also created by warden-b " +
		"at the same time; trying the next /29\n"
	if wA.String() != want || wB.Len() != 0 || len(f.pauses) != 1 {
		t.Errorf("A printed %q, B %q, %d pauses; want %q, nothing, 1",
			wA.String(), wB.String(), len(f.pauses), want)
	}
}

// Two builds that each saw the other both yield and take different blocks.
func TestScanBlocksBothYield(t *testing.T) {
	f := &fakeNetworks{skip: func(name, cidr string) bool {
		return name == "warden-b" && cidr == block(0)
	}}
	toA, toB := make(chan struct{}), make(chan struct{})
	type result struct {
		sub subnet
		err error
	}
	resB := make(chan result)
	var wA, wB bytes.Buffer
	f.onCreate = func(name, cidr string) {
		switch {
		case name == "warden-a" && cidr == block(0):
			go func() {
				sub, err := scanBlocks("docker", "warden-b", &wB)
				resB <- result{sub, err}
			}()
			<-toA
		case name == "warden-b" && cidr == block(0):
			toA <- struct{}{}
			<-toB
		}
	}
	f.onInspect = func(n int) {
		switch n {
		case 1: // A has read, seeing B; B reads next
			toB <- struct{}{}
			<-toA
		case 2: // B has read, seeing A; A goes on alone
			toA <- struct{}{}
			<-toB
		}
	}
	f.install(t)
	subA, err := scanBlocks("docker", "warden-a", &wA)
	if err != nil {
		t.Fatal(err)
	}
	close(toB)
	b := <-resB
	if b.err != nil {
		t.Fatal(b.err)
	}
	if subA.CIDR == b.sub.CIDR || subA.CIDR == block(0) || b.sub.CIDR == block(0) {
		t.Errorf("A kept %s and B %s; want two blocks other than %s",
			subA.CIDR, b.sub.CIDR, block(0))
	}
	if lines(&wA, yieldLine) != 1 || lines(&wB, yieldLine) != 1 {
		t.Errorf("A printed %q and B %q; want a yield line each", wA.String(), wB.String())
	}
}

// A build yields to any network on an overlapping subnet, not only another
// build's (a3), and names it.
func TestScanBlocksYieldsToOtherNetwork(t *testing.T) {
	f := &fakeNetworks{skip: func(string, string) bool { return true }}
	f.add("corp", block(0))
	f.install(t)
	var w bytes.Buffer
	sub, err := scanBlocks("docker", "warden-a", &w)
	if err != nil {
		t.Fatal(err)
	}
	if sub.CIDR != block(1) || lines(&w, "created by corp at the same time") != 1 {
		t.Errorf("kept %s, printed %q; want %s and a yield to corp",
			sub.CIDR, w.String(), block(1))
	}
	if !slices.Equal(f.removed, []string{"warden-a"}) || len(f.pauses) != 1 {
		t.Errorf("removed %q with %d pauses; want warden-a once, 1 pause",
			f.removed, len(f.pauses))
	}
}

// A block the runtime refuses is taken: the next is tried with no reading.
func TestScanBlocksRefusedCreate(t *testing.T) {
	f := &fakeNetworks{refuse: func(cidr string) bool { return cidr == block(0) }}
	f.install(t)
	var w bytes.Buffer
	sub, err := scanBlocks("docker", "warden-a", &w)
	if err != nil {
		t.Fatal(err)
	}
	if sub.CIDR != block(1) || f.lists != 1 || w.Len() != 0 {
		t.Errorf("kept %s after %d listings, printed %q; want %s after 1, nothing",
			sub.CIDR, f.lists, w.String(), block(1))
	}
}

// A network removed between the listing and the inspect fails the reading;
// it is read again, once, and the second reading is used (a9).
func TestScanBlocksReadsAgain(t *testing.T) {
	f := &fakeNetworks{}
	f.add("bridge", "172.17.0.0/16")
	f.add("warden-gone", block(1))
	f.afterList = func(n int) {
		if n == 1 {
			f.drop("warden-gone")
		}
	}
	f.install(t)
	var w bytes.Buffer
	sub, err := scanBlocks("docker", "warden-a", &w)
	if err != nil {
		t.Fatal(err)
	}
	want := "[warden] reading the runtime's networks failed (inspecting networks: " +
		"exit status 1: Error response from daemon: network warden-gone not found); " +
		"reading them again (2 of 5)\n"
	if sub.CIDR != block(0) || w.String() != want || len(f.pauses) != 1 || f.lists != 2 {
		t.Errorf("kept %s, printed %q, %d pauses, %d listings; want %s, %q, 1, 2",
			sub.CIDR, w.String(), len(f.pauses), f.lists, block(0), want)
	}
	if len(f.removed) != 0 {
		t.Errorf("removed %q; want nothing", f.removed)
	}
}

// A check that cannot read the runtime's networks stops the build after
// removing its network, quoting the runtime; a failed reading is retried up
// to five readings, the rest are not (a9).
func TestScanBlocksCheckFails(t *testing.T) {
	const daemonDown = "exit status 1: Cannot connect to the Docker daemon"
	for _, tc := range []struct {
		name    string
		rt      string
		setup   func(f *fakeNetworks)
		err     string
		lists   int
		retries int
	}{
		{"networks removed during five readings", "docker", func(f *fakeNetworks) {
			f.add("churn-1", "10.1.0.0/24")
			f.afterList = func(n int) {
				f.drop(fmt.Sprintf("churn-%d", n))
				f.add(fmt.Sprintf("churn-%d", n+1), "10.1.0.0/24")
			}
		}, "reading the networks failed 5 times: inspecting networks: exit status 1: " +
			"Error response from daemon: network churn-5 not found", 5, 4},
		{"a listing that fails", "docker", func(f *fakeNetworks) {
			f.list = func() ([]string, error) {
				return nil, errors.New(daemonDown)
			}
		}, "reading the networks failed 5 times: listing networks: " + daemonDown, 5, 4},
		{"an output that does not parse", "docker", func(f *fakeNetworks) {
			f.output = "bridge 172.17.0.0/16\nwarden-a <no value>\n"
		},
			`network inspect printed "warden-a <no value>", not a name and its`,
			1, 0},
		{"an empty listing", "docker", func(f *fakeNetworks) {
			f.list = func() ([]string, error) { return nil, nil }
		}, "listing networks: the runtime listed none", 1, 0},
		{"an unknown runtime", "lxc", func(*fakeNetworks) {},
			`no network listing for container runtime "lxc"`, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeNetworks{}
			tc.setup(f)
			f.install(t)
			var w bytes.Buffer
			_, err := scanBlocks(tc.rt, "warden-a", &w)
			if err == nil || !strings.HasPrefix(err.Error(),
				"checking the networks after creating warden-a: ") ||
				!strings.Contains(err.Error(), tc.err) {
				t.Fatalf("scanBlocks error = %v; want the check's, with %q",
					err, tc.err)
			}
			if f.has("warden-a") || !slices.Equal(f.removed, []string{"warden-a"}) {
				t.Errorf("removed %q; want warden-a", f.removed)
			}
			retries := lines(&w, "[warden] reading the runtime's networks failed (")
			n := tc.retries
			if f.lists != tc.lists || retries != n || len(f.pauses) != n {
				t.Errorf("%d listings, %d retry lines, %d pauses; want %d, %d, %d",
					f.lists, retries, len(f.pauses), tc.lists, n, n)
			}
			if n > 0 && lines(&w, fmt.Sprintf("(%d of 5)\n", n+1)) != 1 {
				t.Errorf("printed %q; want the last retry numbered %d of 5",
					w.String(), n+1)
			}
		})
	}
}

// A removal that fails on a yield stops the build with the runtime's error
// and the warden clean fix; with every block taken the error is main's, with
// the same fix.
func TestScanBlocksFixable(t *testing.T) {
	const inUse = "exit status 1: network warden-a has active endpoints"
	for _, tc := range []struct {
		name  string
		setup func(f *fakeNetworks)
		msg   string
	}{
		{"a removal that fails", func(f *fakeNetworks) {
			f.skip = func(string, string) bool { return true }
			f.add("warden-b", block(0))
			f.rmErr = errors.New(inUse)
		}, "removing network warden-a, whose subnet " + block(0) +
			" warden-b also has: " + inUse},
		{"every block taken", func(f *fakeNetworks) {
			f.refuse = func(string) bool { return true }
		}, "no available /29 subnet in " + driver.ContainerBaseCIDR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeNetworks{}
			tc.setup(f)
			f.install(t)
			var w bytes.Buffer
			_, err := scanBlocks("docker", "warden-a", &w)
			var fe *driver.FixableError
			if !errors.As(err, &fe) || fe.Msg != tc.msg || fe.Fix != cleanFix {
				t.Errorf("scanBlocks error = %#v; want %q, fix warden clean",
					err, tc.msg)
			}
			if w.Len() != 0 || len(f.pauses) != 0 {
				t.Errorf("printed %q with %d pauses; want nothing",
					w.String(), len(f.pauses))
			}
		})
	}
}

// Each runtime's template reaches the inspect, and parses that runtime's
// output: docker's sample is docker 29.9.3's, finch's is finch v1.19.0's
// (macos-finch case 5) and podman's is podman 5.8.9's (container-any case
// 3).
func TestNetworkTemplates(t *testing.T) {
	const ipam = "{{.Name}} {{range .IPAM.Config}}{{.Subnet}} {{end}}"
	for _, tc := range []struct {
		rt   string
		tmpl string
		want map[string][]string
	}{
		{"docker", ipam, map[string][]string{
			"bridge": {"172.17.0.0/16"}, "host": nil, "none": nil,
			"warden-k3v9x2ab": {"100.64.87.0/29"},
		}},
		{"finch", ipam, map[string][]string{
			"bridge": {"10.4.0.0/24"}, "warden-csxhr-sample": {"100.64.250.0/29"},
		}},
		{"podman", "{{.Name}} {{range .Subnets}}{{.Subnet}} {{end}}", map[string][]string{
			"podman": {"10.88.0.0/16"}, "warden-csxhr-sample": {"100.64.250.0/29"},
		}},
	} {
		t.Run(tc.rt, func(t *testing.T) {
			tmpl, err := inspectTemplate(tc.rt)
			if err != nil || tmpl != tc.tmpl {
				t.Fatalf("inspectTemplate(%q) = %q, %v; want %q",
					tc.rt, tmpl, err, tc.tmpl)
			}
			f := &fakeNetworks{}
			f.install(t)
			if _, err := scanBlocks(tc.rt, "warden-a", &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(f.tmpls, []string{tc.tmpl}) {
				t.Errorf("inspect ran with %q; want %q", f.tmpls, tc.tmpl)
			}
			out, err := os.ReadFile("testdata/network-inspect-" + tc.rt + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			nets, err := parseSubnets(string(out))
			if err != nil {
				t.Fatal(err)
			}
			got := map[string][]string{}
			for _, n := range nets {
				var cidrs []string
				for _, s := range n.subnets {
					cidrs = append(cidrs, s.String())
				}
				got[n.name] = cidrs
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("parsed %v; want %v", got, tc.want)
			}
		})
	}
	if _, err := inspectTemplate("lxc"); err == nil {
		t.Error(`inspectTemplate("lxc") succeeded; want an error`)
	}
}

// A dual-stack network keeps its IPv4 subnet only: the driver allocates IPv4.
func TestParseSubnetsDualStack(t *testing.T) {
	nets, err := parseSubnets("warden-dual 100.64.87.8/29 fd00:dead:beef::/64 \n")
	if err != nil || len(nets) != 1 || fmt.Sprint(nets[0].subnets) != "[100.64.87.8/29]" {
		t.Errorf("parsed %+v, %v; want warden-dual with 100.64.87.8/29 only", nets, err)
	}
}

// The race: 50 allocations on real goroutines in two groups, each group
// serialized by its own lock as one HOME's lock file serializes its builds,
// on one store whose create never refuses and whose removals land between
// other readings' listing and inspect, so readings are retried under the
// race. No two kept subnets overlap. raceStore makes the two groups' first
// creates meet on one block and removes a network after each of the first
// three listings, so every run yields and retries, whatever the scheduler
// does. The churn is steady, so a build may stop after five failed
// readings, as Decision 5 allows: it keeps nothing and leaves no network.
// At most maxGaveUp of the 50 may stop (measured: 0 or 1 per run), so a
// retry that no longer recovers under the race fails.
func TestScanBlocksRace(t *testing.T) {
	const maxGaveUp = 5
	f := raceStore()
	f.install(t)
	var (
		groups [2]sync.Mutex
		mu     sync.Mutex
		kept   = map[string]*net.IPNet{}
		wg     sync.WaitGroup
		errs   = make(chan error, 100)
		gaveUp atomic.Int32
		out    [50]bytes.Buffer
	)
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g := &groups[i%2]
			g.Lock()
			defer g.Unlock()
			name := fmt.Sprintf("warden-%02d", i)
			sub, err := scanBlocks("docker", name, &out[i])
			if err != nil {
				stopped := "reading the networks failed 5 times"
				if !strings.Contains(err.Error(), stopped) || f.has(name) {
					errs <- fmt.Errorf("%s: %w", name, err)
				}
				gaveUp.Add(1)
				return
			}
			_, own, _ := net.ParseCIDR(sub.CIDR)
			mu.Lock()
			for other, s := range kept {
				if overlaps(own, s) {
					errs <- fmt.Errorf("%s kept %s while %s had %s",
						name, own, other, s)
				}
			}
			kept[name] = own
			mu.Unlock()
			runtime.Gosched() // the build runs while others allocate
			mu.Lock()
			delete(kept, name)
			mu.Unlock()
			f.drop(name)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var yields, retries int
	for i := range out {
		yields += lines(&out[i], yieldLine)
		retries += lines(&out[i], "reading them again")
	}
	t.Logf("%d yields, %d readings retried, %d builds stopped", yields, retries, gaveUp.Load())
	if yields == 0 || retries < 3 {
		t.Errorf("%d yields, %d readings retried; want a yield and 3 or more retries",
			yields, retries)
	}
	if n := gaveUp.Load(); n > maxGaveUp {
		t.Errorf("%d of 50 builds stopped after %d failed readings; want at most %d",
			n, maxReadings, maxGaveUp)
	}
}

// raceStore is TestScanBlocksRace's store. Its first create waits, up to
// ten seconds, for a second, so the two groups' first allocations both
// create the first block before either reads: one of them yields. Three
// networks outside the range are each removed just after one of the first
// three listings, so those readings fail and are read again.
func raceStore() *fakeNetworks {
	f := &fakeNetworks{skip: func(string, string) bool { return true }, deferRm: true}
	for i := 1; i <= 3; i++ {
		f.add(fmt.Sprintf("other-%d", i), fmt.Sprintf("10.99.%d.0/24", i))
	}
	met := make(chan struct{})
	var creates atomic.Int32
	f.onCreate = func(string, string) {
		switch creates.Add(1) {
		case 1:
			select {
			case <-met:
			case <-time.After(10 * time.Second):
			}
		case 2:
			close(met)
		}
	}
	f.afterList = func(n int) {
		if n <= 3 {
			_ = f.rm(fmt.Sprintf("other-%d", n))
		}
		runtime.Gosched()
	}
	return f
}
