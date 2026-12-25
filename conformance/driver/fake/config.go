package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// config is the fake's settings for one command, each with the place it
// came from.
type config struct {
	greeting, greetingFrom string
	shout                  bool
	refresh, refreshFrom   string
	// relay are the relay's five keys' values, each with its place, by
	// key.
	relay, relayFrom map[string]string
}

// relayKeys are the relay's common keys the fake lists, for run.
var relayKeys = []string{"relay_shapes", "relay_source", "relay_verify",
	"relay_memory_mb", "relay_cpus"}

// readConfig reads the fake's settings for command, by the contract's
// rules (DRV-C2 to DRV-C8): its flags from args, then its keys from the one
// file the request names, its own table before [driver].
func readConfig(command, file string, args []string, probe bool) (*config, error) {
	cfg := &config{greeting: "hello", greetingFrom: "the default"}
	if err := cfg.fromArgs(command, args); err != nil {
		return nil, err
	}
	switch {
	case file != "":
	case fault == faultCwdConfig:
		if _, err := os.Stat("warden.toml"); err == nil {
			file = "warden.toml"
		}
	case fault == faultWardenConfig:
		file = os.Getenv("WARDEN_CONFIG")
	}
	if command == "reap" && fault == faultReapConfigGone && file != "" {
		if _, err := os.Stat(file); err != nil {
			return nil, &fixable{msg: fmt.Sprintf("config file %s: %v", file, err)}
		}
	}
	if file == "" || !slices.Contains(greetingCommands, command) {
		return cfg, nil
	}
	tree, err := load(file)
	if err == nil {
		err = refuseAnotherCase(command, file, tree)
	}
	if err != nil {
		return nil, err
	}
	if err := cfg.fromFile(command, file, tree); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *config) fromArgs(command string, args []string) error {
	for _, a := range args {
		v, isGreeting := strings.CutPrefix(a, "--greeting=")
		switch {
		case isGreeting && slices.Contains(greetingCommands, command):
			if v != "" {
				c.greeting, c.greetingFrom = v, "--greeting"
			}
		case a == "--shout" && command == "run":
			c.shout = true
		case fault == faultAcceptArg:
		default:
			return &fixable{msg: fmt.Sprintf("unknown flag %s for driver %q on %s", a,
				name,
				command),
				fix: "remove it; the fake's flags are --greeting and --shout"}
		}
	}
	return nil
}

func load(file string) (map[string]any, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &fixable{msg: fmt.Sprintf("config file %s does not exist", file),
			fix: "create it, or name a config file that exists"}
	}
	if err != nil {
		return nil, &fixable{msg: fmt.Sprintf("reading config file %s: %v", file, err)}
	}
	var tree map[string]any
	if _, err := toml.Decode(string(data), &tree); err != nil {
		return nil, &fixable{msg: fmt.Sprintf("parsing %s: %v", file, err),
			fix: "fix the TOML syntax in " + file}
	}
	return tree, nil
}

func table(tree map[string]any, path ...string) map[string]any {
	cur := tree
	for _, p := range path {
		next, ok := cur[p].(map[string]any)
		if !ok {
			return nil
		}
		cur = next
	}
	return cur
}

func (c *config) fromFile(command, file string, tree map[string]any) error {
	if fault == faultRefuseUnowned {
		for k := range tree {
			if k != "driver" {
				return &fixable{msg: file + ": unknown table [" + k + "]"}
			}
		}
	}
	own, common := table(tree, "driver", name), table(tree, "driver")
	if err := c.greetingFromFile(file, own); err != nil {
		return err
	}
	if fault == faultUnlistedCommon {
		if v, ok := common["image_min_grace"]; ok {
			if _, err := age(v); err != nil {
				msg := fmt.Sprintf("%s [driver] image_min_grace: %v", file, err)
				return &fixable{msg: msg}
			}
		}
	}
	if command != "run" {
		return nil
	}
	places := []struct {
		t     map[string]any
		label string
	}{{own, "[driver.fake]"}, {common, "[driver]"}}
	if fault == faultDriverFirst {
		slices.Reverse(places)
	}
	for _, p := range places {
		v, ok := p.t["image_refresh_after"]
		if !ok {
			continue
		}
		s, err := age(v)
		if err != nil && fault != faultWrongType {
			return &fixable{msg: fmt.Sprintf("%s %s image_refresh_after: %v", file,
				p.label, err), fix: `set it to an age such as "7d" or "36h"`}
		}
		c.refresh, c.refreshFrom = s, file+" "+p.label+" image_refresh_after"
		break
	}
	return c.relayFromFile(file, places)
}

// relayFromFile reads the relay's five keys, each from the first of places
// that sets it, and refuses a value the contract refuses (DRV-C13 to
// DRV-C16).
func (c *config) relayFromFile(file string, places []struct {
	t     map[string]any
	label string
}) error {
	lenient := fault == faultWrongType || fault == faultAcceptRelayValue
	c.relay, c.relayFrom = map[string]string{}, map[string]string{}
	for _, key := range relayKeys {
		for _, p := range places {
			v, ok := p.t[key]
			if !ok {
				continue
			}
			from := file + " " + p.label + " " + key
			s, err := relayValue(key, v)
			if err != nil && !lenient {
				return &fixable{msg: fmt.Sprintf("%s: %v", from, err),
					fix: "see the key's usage in the fake's describe"}
			}
			c.relay[key], c.relayFrom[key] = s, from
			break
		}
	}
	return nil
}

// relayValue checks the value of one of the relay's keys as the contract
// says (DRV-C13 to DRV-C16), and returns it as the fake echoes it.
func relayValue(key string, v any) (string, error) {
	if key == "relay_memory_mb" || key == "relay_cpus" {
		n, ok := v.(int64)
		switch {
		case !ok:
			return "", fmt.Errorf("want an integer, not %T", v)
		case n < 1:
			return "", fmt.Errorf("%d is below the floor of 1", n)
		}
		return strconv.FormatInt(n, 10), nil
	}
	if key != "relay_shapes" {
		s, ok := v.(string)
		switch {
		case !ok:
			return "", fmt.Errorf("want a string, not %T", v)
		case key == "relay_verify" && !isCheck(s):
			return "", fmt.Errorf("%q is not a check: it is none, manifest, or "+
				"sha256: followed by 64 lowercase hexadecimal digits", s)
		}
		return s, nil
	}
	list, ok := v.([]any)
	if !ok {
		return "", fmt.Errorf("want an array of strings, not %T", v)
	}
	var entries []string
	for _, e := range list {
		s, ok := e.(string)
		switch {
		case !ok:
			return "", fmt.Errorf("want an array of strings, not one holding %T", e)
		case !slices.Contains(compatible, s):
			return "", fmt.Errorf("%q is not one of the fake's compatible "+
				"entries (%s)", s, strings.Join(compatible, ", "))
		case slices.Contains(entries, s):
			return "", fmt.Errorf("%q is given twice", s)
		}
		entries = append(entries, s)
	}
	return "[" + strings.Join(entries, ", ") + "]", nil
}

// isCheck reports whether s is one of the named checks of seam 8.
func isCheck(s string) bool {
	digest, isSHA := strings.CutPrefix(s, "sha256:")
	if !isSHA {
		return s == "none" || s == "manifest"
	}
	if len(digest) != 64 {
		return false
	}
	for _, r := range digest {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// greetingFromFile reads [driver.fake] greeting when no flag set it.
func (c *config) greetingFromFile(file string, own map[string]any) error {
	v, ok := own["greeting"]
	if !ok || c.greetingFrom == "--greeting" {
		return nil
	}
	s, isString := v.(string)
	if !isString && fault != faultWrongType {
		return &fixable{msg: fmt.Sprintf("%s [driver.fake] greeting: want a string, "+
			"not %T", file, v), fix: "set it to a string"}
	}
	if !isString {
		s = fmt.Sprint(v)
	}
	c.greeting, c.greetingFrom = s, file+" [driver.fake] greeting"
	return nil
}

// age checks that v is a string holding an age: a Go duration, or a number
// of days followed by d. An empty string is the driver's default.
func age(v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("want a string holding an age, not %T", v)
	}
	if s == "" {
		return s, nil
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		if n, err := strconv.ParseFloat(days, 64); err == nil && n >= 0 {
			return s, nil
		}
	} else if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return s, nil
	}
	return "", fmt.Errorf("invalid age %q", s)
}

// echo prints each setting and its place on stderr, which is how the
// suite's self-test sees which place won (DRV-C8).
func (c *config) echo() {
	fmt.Fprintf(os.Stderr, "warden-driver-fake: greeting=%q from %s\n", c.greeting,
		c.greetingFrom)
	from := c.refreshFrom
	if from == "" {
		from = "the default"
	}
	fmt.Fprintf(os.Stderr, "warden-driver-fake: image_refresh_after=%q from %s\n",
		c.refresh, from)
	for _, key := range relayKeys {
		from := c.relayFrom[key]
		if from == "" {
			from = "the default"
		}
		fmt.Fprintf(os.Stderr, "warden-driver-fake: %s=%q from %s\n", key, c.relay[key],
			from)
	}
}

// refuseAnotherCase refuses a file that writes a place of one of the fake's
// keys for command in another ASCII letter case, before any value is read
// (DRV-C12): a TOML library reads keys exactly, so without this the user's
// value would be dropped without a word.
func refuseAnotherCase(command, file string, tree map[string]any) error {
	if fault == faultAcceptCase {
		return nil
	}
	places := []string{"driver.fake.greeting"}
	if command == "run" {
		places = append(places, "driver.image_refresh_after",
			"driver.fake.image_refresh_after")
		for _, k := range relayKeys {
			places = append(places, "driver."+k, "driver.fake."+k)
		}
	}
	for _, place := range places {
		var found []string
		walkFolded(tree, strings.Split(place, "."), "", &found)
		found = slices.DeleteFunc(found, func(f string) bool { return f == place })
		if len(found) == 0 {
			continue
		}
		slices.Sort(found)
		return &fixable{msg: fmt.Sprintf("%s: %s: keys are case-sensitive, and the "+
			"fake driver reads %s", file, strings.Join(found, " and "), place),
			fix: "write it as " + place}
	}
	return nil
}

// walkFolded adds to found every dotted path in tree equal to parts when
// ASCII letters are folded; at is the path so far.
func walkFolded(tree map[string]any, parts []string, at string, found *[]string) {
	for k, v := range tree {
		if !strings.EqualFold(k, parts[0]) || !isASCII(k) {
			continue
		}
		here := strings.TrimPrefix(at+"."+k, ".")
		if len(parts) == 1 {
			*found = append(*found, here)
		} else if sub, ok := v.(map[string]any); ok {
			walkFolded(sub, parts[1:], here, found)
		}
	}
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
