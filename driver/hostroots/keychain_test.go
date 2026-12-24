package hostroots

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// fakeKeychain plays /usr/bin/security: the system's roots, the keychain
// search list's certificates, and the two domains' settings as the plist
// each export writes, "" for a domain that has none.
type fakeKeychain struct {
	system, own [][]byte
	user, admin string
	fail        string // the command that fails, for a reason of its own
	// exportError is what the export of a domain without settings says
	// after the name of the call, noSettings unless it is set.
	exportError string
	// noSettings is this Mac's message for errSecNoTrustSettings, in its
	// user's language; English unless it is set.
	noSettings string
}

func (f *fakeKeychain) run(args ...string) ([]byte, error) {
	if args[0] == f.fail {
		return nil, &toolError{args: args, stderr: "no", err: errors.New("exit status 1")}
	}
	if args[0] == "find-certificate" {
		ders := f.own
		if args[len(args)-1] == systemRoots {
			ders = f.system
		}
		var out []byte
		for _, d := range ders {
			out = append(out, encodePEM(d)...)
		}
		return out, nil
	}
	none := cmp.Or(f.noSettings, "No Trust Settings were found.")
	if args[0] == "error" {
		if !slices.Equal(args, []string{"error", "-25263"}) {
			return nil, fmt.Errorf("asked for %q", args)
		}
		// It exits with 1 although it did what was asked.
		return nil, &toolError{args: args, err: errors.New("exit status 1"),
			stdout: "Error: 0xFFFF9D51 -25263 " + none + "\n"}
	}
	settings := f.user
	if slices.Contains(args, "-d") {
		settings = f.admin
	}
	if settings == "" {
		return nil, &toolError{args: args, err: errors.New("exit status 1"),
			stderr: "SecTrustSettingsCreateExternalRepresentation: " +
				cmp.Or(f.exportError, none) + "\n"}
	}
	return nil, os.WriteFile(args[len(args)-1], []byte(settings), 0o600)
}

// entry is a certificate and the dictionaries of its trustSettings.
type entry struct {
	der      []byte
	settings string
}

// settings is an export: each certificate with the dictionaries of its
// trustSettings, or with no such key when there is none.
func settings(of ...entry) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>trustList</key><dict>`)
	for _, e := range of {
		fmt.Fprintf(&b, "<key>%s</key><dict><key>modDate</key><date>2026-01-01T00:00:00Z</date>",
			thumbprint(e.der))
		if s := e.settings; s != "" {
			b.WriteString("<key>trustSettings</key><array>" + s + "</array>")
		}
		b.WriteString("</dict>")
	}
	b.WriteString("</dict><key>trustVersion</key><integer>1</integer></dict></plist>")
	return b.String()
}

// constraint is one usage constraint, of the policy with the result.
func constraint(policy []byte, result int, more string) string {
	s := "<dict>"
	if policy != nil {
		s += "<key>kSecTrustSettingsPolicy</key><data>\n\t" +
			base64.StdEncoding.EncodeToString(policy) + "\n\t</data>"
	}
	if result != 0 {
		s += fmt.Sprintf("<key>kSecTrustSettingsResult</key><integer>%d</integer>", result)
	}
	return s + more + "</dict>"
}

// A Mac with no settings of its own sends the system's roots and nothing of
// the keychains. macOS answers that there are none with an error or, as macOS
// 26 mostly does, with an empty list.
func TestReadKeychainsPlain(t *testing.T) {
	for _, none := range []string{"", settings()} {
		f := &fakeKeychain{system: [][]byte{newRoot(t, "apple")},
			own: [][]byte{newRoot(t, "mine")}, user: none, admin: none}
		r, err := readKeychains(f.run, testNow)
		if err != nil {
			t.Fatal(err)
		}
		wantSent(t, r, "apple")
		if len(r.LeftOut) != 0 {
			t.Errorf("left out %s", leftOut(r))
		}
	}
}

// What each trust setting makes of a system root and of a certificate of the
// host's own, in the user's settings and in the administrator's.
func TestReadKeychainsSettings(t *testing.T) {
	email := []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x63, 0x64, 0x01, 0x08}
	host := "<key>kSecTrustSettingsPolicyString</key><string>a.example</string>"
	app := "<key>kSecTrustSettingsApplication</key><data>AA==</data>"
	named := func(name string) string {
		return "<key>kSecTrustSettingsPolicyName</key><string>" + name + "</string>"
	}
	for _, tc := range []struct {
		name        string
		constraints string
		system, own bool // whether each is sent
	}{
		{"always trust, with no constraint", "", true, true},
		{"trust root for TLS", constraint(sslPolicy, resultTrustRoot, ""), true, true},
		{"trust with no result", constraint(sslPolicy, 0, ""), true, true},
		{"never trust", constraint(nil, resultDeny, ""), false, false},
		{"never trust for TLS", constraint(email, resultTrustRoot, "") +
			constraint(sslPolicy, resultDeny, ""), false, false},
		{"never trust for one host", constraint(sslPolicy, resultDeny, host), false, false},
		// Another use's settings say nothing of TLS: the system root stays
		// as macOS ships it, and the host's own was never trusted for it.
		{"never trust for email", constraint(email, resultDeny, ""), true, false},
		{"trust for email", constraint(email, resultTrustRoot, ""), true, false},
		// Trust under a condition is not trust to a relay.
		{"trust for one host", constraint(sslPolicy, resultTrustRoot, host), true, false},
		{"trust for one app", constraint(sslPolicy, resultTrustRoot, app), true, false},
		{"unspecified", constraint(sslPolicy, 4, ""), true, false},
		// TLS's servers and its clients share one policy, and its name tells
		// them apart: macOS writes it into every setting of it.
		{"trust for TLS servers", constraint(sslPolicy, resultTrustRoot, named("sslServer")),
			true, true},
		{"trust for TLS clients", constraint(sslPolicy, resultTrustRoot, named("sslClient")),
			true, false},
		{"trust for TLS clients and servers",
			constraint(sslPolicy, resultTrustRoot, named("sslClient")) +
				constraint(sslPolicy, resultTrustRoot, named("sslServer")), true, true},
		{"trust for a name that is no text", constraint(sslPolicy, resultTrustRoot,
			"<key>kSecTrustSettingsPolicyName</key><integer>1</integer>"), true, false},
		{"never trust for TLS clients", constraint(sslPolicy, resultDeny, named("sslClient")),
			false, false},
		// An error to pass over widens trust; a member that is not known may
		// narrow it.
		{"trust with an error allowed", constraint(sslPolicy, resultTrustRoot,
			"<key>kSecTrustSettingsAllowedError</key><integer>-2147409654</integer>"), true, true},
		{"trust under what is not known", constraint(sslPolicy, resultTrustRoot,
			"<key>kSecTrustSettingsNew</key><true/>"), true, false},
	} {
		for _, domain := range []string{"user", "admin"} {
			t.Run(tc.name+", "+domain, func(t *testing.T) {
				sys, own := newRoot(t, "apple"), newRoot(t, "mine")
				f := &fakeKeychain{system: [][]byte{sys},
					own: [][]byte{newRoot(t, "client"), own}}
				s := settings(entry{sys, tc.constraints}, entry{own, tc.constraints})
				if domain == "user" {
					f.user = s
				} else {
					f.admin = s
				}
				r, err := readKeychains(f.run, testNow)
				if err != nil {
					t.Fatal(err)
				}
				var want []string
				if tc.system {
					want = append(want, "apple")
				} else {
					wantLeftOut(t, r, "apple", "its trust was removed in the keychain")
				}
				if tc.own {
					want = append(want, "mine")
				} else {
					wantLeftOut(t, r, "mine", "its trust settings do not allow it "+
						"for TLS without a condition")
				}
				wantSent(t, r, want...)
			})
		}
	}
}

// A denial in one domain stands against trust in the other, and "trust root"
// is no trust for a certificate that is not self-issued.
func TestReadKeychainsDomains(t *testing.T) {
	yes, no := constraint(nil, resultTrustRoot, ""), constraint(nil, resultDeny, "")
	a, b := newRoot(t, "a"), newRoot(t, "b")
	mid := newCert(t, "mid", "above", testNow.AddDate(1, 0, 0))
	as := newCert(t, "as root", "above", testNow.AddDate(1, 0, 0))
	f := &fakeKeychain{own: [][]byte{a, b, mid, as},
		user: settings(entry{a, yes}, entry{b, no}, entry{mid, yes},
			entry{as, constraint(nil, resultTrustAsRoot, "")}),
		admin: settings(entry{a, no}, entry{b, yes})}
	r, err := readKeychains(f.run, testNow)
	if err != nil {
		t.Fatal(err)
	}
	wantSent(t, r, "as root")
}

// Whatever cannot be read stops the build: a root whose trust was removed
// would be sent.
func TestReadKeychainsErrors(t *testing.T) {
	sys := newRoot(t, "apple")
	for name, f := range map[string]*fakeKeychain{
		"the roots":           {fail: "find-certificate"},
		"the settings":        {fail: "trust-settings-export"},
		"not a property list": {user: "nonsense"},
		"no trust list":       {user: "<plist><dict></dict></plist>"},
		"cut short":           {user: settings(entry{sys, ""})[:300]},
		// The call that fails when there are no settings fails with others too.
		"a malformed record": {exportError: "The trust settings record was corrupted."},
		// No message: nothing tells it from any other failure.
		"no message for having none": {fail: "error"},
		"a result that is no number": {user: settings(entry{sys,
			"<dict><key>kSecTrustSettingsResult</key><string>3</string></dict>"})},
		"a certificate given twice": {user: settings(entry{sys, constraint(nil, resultDeny, "")},
			entry{sys, ""})},
		// The settings of every root that has none of its own.
		"settings of no certificate": {user: strings.Replace(settings(entry{sys, ""}),
			thumbprint(sys), "kSecTrustRecordDefaultRootCert", 1)},
	} {
		f.system = [][]byte{sys}
		if r, err := readKeychains(f.run, testNow); err == nil {
			t.Errorf("%s: sent %q", name, sentNames(r))
		}
	}
}

// That a domain has no settings is told by the message of that one status,
// which security prints in the user's language.
func TestReadKeychainsNoSettingsInAnyLanguage(t *testing.T) {
	for _, message := range []string{"No Trust Settings were found.",
		"Es wurden keine Vertrauenseinstellungen gefunden."} {
		f := &fakeKeychain{system: [][]byte{newRoot(t, "apple")}, noSettings: message}
		r, err := readKeychains(f.run, testNow)
		if err != nil {
			t.Fatal(err)
		}
		wantSent(t, r, "apple")
	}
}
