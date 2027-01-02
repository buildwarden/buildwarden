package relaycfg

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestCheckUpstreamAllow(t *testing.T) {
	link := defaultLink
	const notPrivate = "is not a private or link-local address: a build reaches " +
		"public addresses without it, and never loopback"
	inside := &BuildLink{Prefix: "10.9.0.0/30", Relay: "10.9.0.1", Guest: "10.9.0.2"}
	tests := []struct {
		name string
		list []string
		link *BuildLink
		want string // the error; empty for valid
	}{
		{"addresses and networks", []string{"10.20.0.80", "192.168.7.0/24"}, &link, ""},
		{"the whole of each range", []string{"10.0.0.0/8", "172.16.0.0/12",
			"192.168.0.0/16", "169.254.0.0/16"}, nil, ""},
		{"the metadata addresses", []string{"169.254.169.254", "100.100.100.200",
			"100.100.100.200/32"}, nil, ""},
		// The relay refuses the link inside it whatever the list says.
		{"a network that contains the link", []string{"10.0.0.0/8"}, inside, ""},
		{"empty", nil, nil, "empty list (omit the field for no exceptions)"},
		{"a name", []string{"mirror.example"}, nil,
			`"mirror.example" is not an IPv4 address or network`},
		{"IPv6", []string{"fd00::80"}, nil, `"fd00::80" is not an IPv4 address or network`},
		{"an IPv6 network", []string{"fd00::/8"}, nil,
			`"fd00::/8" is not an IPv4 address or network`},
		{"IPv4 mapped into IPv6", []string{"::ffff:10.20.0.80"}, nil,
			`"::ffff:10.20.0.80" is not an IPv4 address or network`},
		{"a port", []string{"10.20.0.80:443"}, nil,
			`"10.20.0.80:443" is not an IPv4 address or network`},
		{"host bits", []string{"10.20.0.80/24"}, nil,
			`"10.20.0.80/24" is not a network address (did you mean 10.20.0.0/24?)`},
		{"public", []string{"10.20.0.80", "203.0.113.7"}, nil, `"203.0.113.7" ` + notPrivate},
		{"loopback", []string{"127.0.0.1"}, nil, `"127.0.0.1" ` + notPrivate},
		{"everything", []string{"0.0.0.0/0"}, nil, `"0.0.0.0/0" ` + notPrivate},
		{"wider than its range", []string{"172.0.0.0/11"}, nil, `"172.0.0.0/11" ` + notPrivate},
		{"wider than the one metadata address", []string{"100.100.100.0/24"}, nil,
			`"100.100.100.0/24" ` + notPrivate},
		{"the relay's end of the link", []string{"10.9.0.1"}, inside,
			`"10.9.0.1" is inside the build link 10.9.0.0/30`},
		{"the link", []string{"10.9.0.0/30"}, inside,
			`"10.9.0.0/30" is inside the build link 10.9.0.0/30`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckUpstreamAllow(tt.list, tt.link)
			if got := errText(err); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// The claim carries the list as it was written, and leaves the field out when
// there is none; the rest of the claim is Config's own.
func TestClaimBodyUpstreamAllow(t *testing.T) {
	for _, want := range [][]string{{"10.20.0.80", "192.168.7.0/24"}, nil} {
		b, err := claimBody(Config{CollectorURL: "http://x", UpstreamAllow: want})
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			CollectorURL  string    `json:"collector_url"`
			UpstreamAllow *[]string `json:"upstream_allow"`
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if got.CollectorURL != "http://x" ||
			(got.UpstreamAllow != nil) != (want != nil) ||
			want != nil && !slices.Equal(*got.UpstreamAllow, want) {
			t.Errorf("%v: claim %s", want, b)
		}
	}
}

// This repository's relay does not refuse private addresses in vm mode, so it
// must refuse the list rather than take it, and stay claimable.
func TestServeRefusesUpstreamAllow(t *testing.T) {
	addr, served := serveOnce(t, func(Config, http.RoundTripper) (Identity, error) {
		return Identity{CACert: "PEM"}, nil
	})
	cfg := Config{CollectorURL: "http://x", UpstreamAllow: []string{"10.20.0.80"}}
	_, err := Claim(claimCtx(t), addr, "", cfg)
	if !errors.Is(err, ErrRejected) ||
		!strings.Contains(err.Error(), `unknown field "upstream_allow"`) {
		t.Fatalf("err = %v, want the field refused as unknown", err)
	}
	cfg.UpstreamAllow = nil
	if _, err := Claim(claimCtx(t), addr, "", cfg); err != nil {
		t.Fatalf("the claim without it: %v", err)
	}
	if err := <-served; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}
