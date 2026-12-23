package hostroots

import (
	"errors"
	"testing"
)

// This Mac's own security gives the message that tells a domain without trust
// settings from one whose settings cannot be read, and the message of a
// damaged record is another.
func TestLiveNoTrustSettings(t *testing.T) {
	needLive(t)
	message, err := noSettingsMessage(runSecurity)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("no trust settings: %q", message)
	for said, want := range map[string]bool{
		message: true,
		"The Trust Settings Record was corrupted.": false,
		"": false,
	} {
		none, err := hasNone(runSecurity, &toolError{args: []string{"trust-settings-export"},
			stderr: exportCall + ": " + said + "\n", err: errors.New("exit status 1")})
		if err != nil || none != want {
			t.Errorf("%q: none is %v, want %v; %v", said, none, want, err)
		}
	}
}
