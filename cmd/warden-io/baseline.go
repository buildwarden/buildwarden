package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The baseline is what initialize sets up in every build environment, from the
// relay's CA in the forms the relay serves it, and nothing else: trust-store and
// build-system integrations, and best-practice defaults. It is not configurable
// (BOOT-05). A build sets anything else in its own script, whose ENV lines
// override these.

// The Java truststore the relay serves, and its password. A truststore holds
// only public certificates: the password is an integrity key, not a secret, and
// changeit is the JDK's own default (relay-guest-api GUEST-59).
const (
	truststoreURL = "http://artifacts/ca.jks"
	jksPassword   = "changeit"
)

// bundleEnv are the variables tools read for an explicit CA bundle path.
var bundleEnv = []string{
	"SSL_CERT_FILE",
	"REQUESTS_CA_BUNDLE",
	"CURL_CA_BUNDLE",
	"NODE_EXTRA_CA_CERTS",
	"PIP_CERT",
	"CARGO_HTTP_CAINFO",
	"NIX_SSL_CERT_FILE",
	"HEX_CACERTS_PATH",
}

// applyBaseline saves the relay's Java truststore, writes the Bazel system rc, and
// returns the baseline environment. bundle is the system CA bundle path ("" if
// none).
func applyBaseline(bundle string) (map[string]string, error) {
	env := map[string]string{
		"SOURCE_DATE_EPOCH": "0",
		"UV_NATIVE_TLS":     "1",
	}
	if bundle != "" {
		for _, k := range bundleEnv {
			env[k] = bundle
		}
	}

	jksPath := filepath.Join(wardenDataDir(), "certs.jks")
	if err := saveTruststore(jksPath); err != nil {
		return nil, fmt.Errorf("Java truststore: %w", err) //nolint:staticcheck // a name
	}
	trust := filepath.ToSlash(jksPath)
	jvm := "-Djavax.net.ssl.trustStore=" + trust +
		" -Djavax.net.ssl.trustStorePassword=" + jksPassword
	env["MAVEN_OPTS"] = jvm
	env["GRADLE_OPTS"] = jvm

	rc := "startup --host_jvm_args=-Djavax.net.ssl.trustStore=" + trust +
		" --host_jvm_args=-Djavax.net.ssl.trustStorePassword=" + jksPassword + "\n"
	if err := writeFileMkdir(bazelSystemRC(), []byte(rc), 0o644); err != nil {
		return nil, fmt.Errorf("writing bazelrc: %w", err)
	}
	return env, nil
}

// saveTruststore writes the Java truststore the relay serves to path, unchanged.
// There is no other source: a relay that does not serve it whole stops the build
// before its script runs, since a build tool would only fail later, on a
// certificate error that does not say why.
func saveTruststore(path string) error {
	data, status, err := relayGet(truststoreURL)
	if asked := (*url.Error)(nil); errors.As(err, &asked) {
		err = asked.Err // without the address, which the line below gives
	}
	if err != nil {
		return fmt.Errorf("GET %s: %w", truststoreURL, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("GET %s: the relay answered %d, and it must serve its CA in "+
			"this form (relay-guest-api GUEST-59)", truststoreURL, status)
	}
	return writeFileMkdir(path, data, 0o644)
}

func writeFileMkdir(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}

// named is err said of the file p, without the system call's own words.
func named(p string, err error) error {
	if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		err = pe.Err
	}
	if le := (*os.LinkError)(nil); errors.As(err, &le) {
		err = le.Err
	}
	return fmt.Errorf("%s: %w", p, err)
}

// shellEnvScript renders env as POSIX sh exports, sorted, plus a cd into
// workdir, for an interactive shell to source (initialize --hold).
func shellEnvScript(env map[string]string, workdir string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "export %s=%s\n", k, shQuote(env[k]))
	}
	if workdir != "" {
		fmt.Fprintf(&b, "cd %s\n", shQuote(workdir))
	}
	return b.String()
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
