package relaycfg

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// This repository's relay waits for nothing at the completion, so it must
// refuse the field rather than take it, and stay claimable.
func TestServeRefusesTrailingDownloadTimeout(t *testing.T) {
	addr, served := serveOnce(t, func(Config, http.RoundTripper) (Identity, error) {
		return Identity{CACert: "PEM"}, nil
	})
	cfg := Config{CollectorURL: "http://x", TrailingDownloadTimeout: -1}
	_, err := Claim(claimCtx(t), addr, "", cfg)
	if !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(),
		`unknown field "trailing_download_timeout_seconds"`) {
		t.Fatalf("err = %v, want the field refused as unknown", err)
	}
	cfg.TrailingDownloadTimeout = 0
	if _, err := Claim(claimCtx(t), addr, "", cfg); err != nil {
		t.Fatalf("the claim without it: %v", err)
	}
	if err := <-served; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}
