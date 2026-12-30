package bootstrap

import "testing"

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		mode     string
		wantErr  bool
	}{
		{name: "empty", in: "", mode: TrustAppend},
		{
			name: "exclusive", in: `{"version":1,"trust":{"mode":"exclusive"}}`,
			mode: TrustExclusive,
		},
		{name: "no mode", in: `{"version":1}`, mode: TrustAppend},
		{name: "unknown key", in: `{"version":1,"env":{"LD_PRELOAD":"x"}}`, wantErr: true},
		{name: "unknown mode", in: `{"version":1,"trust":{"mode":"none"}}`, wantErr: true},
		{name: "future version", in: `{"version":2}`, wantErr: true},
		{name: "trailing", in: `{"version":1} {}`, wantErr: true},
		// What encoding/json alone lets through (bootstrap-config BOOTCFG-10,
		// -12): each of these was read as a config once.
		{name: "JSON white space", in: " \t\r\n", mode: TrustAppend},
		{name: "white space around", in: "\n{\"version\" : 1}\r\n", mode: TrustAppend},
		{name: "form feed", in: "\f", wantErr: true},
		{name: "no-break space", in: "\u00a0", wantErr: true},
		{name: "byte order mark", in: "\ufeff{\"version\":1}", wantErr: true},
		{name: "case", in: `{"Version":1}`, wantErr: true},
		{name: "case, nested", in: `{"version":1,"trust":{"MODE":"exclusive"}}`, wantErr: true},
		{name: "folded case", in: `{"ver\u017fion":1}`, wantErr: true},
		{name: "twice", in: `{"version":2,"version":1}`, wantErr: true},
		{name: "twice, the second null", wantErr: true,
			in: `{"version":1,"trust":{"mode":"exclusive"},"trust":null}`},
		{name: "twice, nested", wantErr: true,
			in: `{"version":1,"trust":{"mode":"exclusive","mode":"append"}}`},
		{name: "a brace after", in: `{"version":1}}`, wantErr: true},
		{name: "a bracket after", in: `{"version":1}]garbage`, wantErr: true},
		{name: "cut short", in: `{"version":1`, wantErr: true},
		{name: "no version", in: `{"trust":{"mode":"exclusive"}}`, wantErr: true},
		{name: "null version", in: `{"version":null}`, wantErr: true},
		{name: "fraction", in: `{"version":1.0}`, wantErr: true},
		{name: "exponent", in: `{"version":1e0}`, wantErr: true},
		{name: "version as a string", in: `{"version":"1"}`, wantErr: true},
		{name: "null", in: `null`, wantErr: true},
		{name: "array", in: `[{"version":1}]`, wantErr: true},
		{name: "trust as a string", in: `{"version":1,"trust":"exclusive"}`, wantErr: true},
		{name: "mode as a number", in: `{"version":1,"trust":{"mode":1}}`, wantErr: true},
		{name: "mode in another case", in: `{"version":1,"trust":{"mode":"Exclusive"}}`, wantErr: true},
		{name: "null trust", in: `{"version":1,"trust":null}`, mode: TrustAppend},
		{name: "empty trust", in: `{"version":1,"trust":{}}`, mode: TrustAppend},
		{name: "null mode", in: `{"version":1,"trust":{"mode":null}}`, mode: TrustAppend},
		{name: "empty mode", in: `{"version":1,"trust":{"mode":""}}`, mode: TrustAppend},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Parse([]byte(tc.in))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if err == nil && c.TrustMode() != tc.mode {
				t.Errorf("mode = %q, want %q", c.TrustMode(), tc.mode)
			}
		})
	}
}

func TestForGuestRoundTrip(t *testing.T) {
	for guest, mode := range map[string]string{
		"": TrustExclusive, "linux": TrustExclusive,
		"windows": TrustAppend, "darwin": TrustAppend,
	} {
		c, err := Parse(ForGuest(guest).Marshal())
		if err != nil {
			t.Fatal(err)
		}
		if c.TrustMode() != mode {
			t.Errorf("%q: mode %q, want %q", guest, c.TrustMode(), mode)
		}
	}
}
