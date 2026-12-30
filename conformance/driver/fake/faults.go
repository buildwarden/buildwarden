package main

import "os"

// The faults WARDEN_FAKE_FAULT may name, each a way a driver can break the
// contract. The suite's self-test checks that the check of each fails under
// it; the six from no-teardown on are the lifecycle tier's, and the last
// four the guest's (DRV-84, DRV-44).
const (
	faultStrayStdout       = "stray-stdout"
	faultWrongExit         = "wrong-exit-code"
	faultUndeclaredCommand = "undeclared-command"
	faultAcceptArg         = "accept-undeclared-argument"
	faultCwdConfig         = "read-cwd-warden-toml"
	faultRefuseUnowned     = "refuse-unowned-table"
	faultUnlistedCommon    = "read-unlisted-common-key"
	faultWardenConfig      = "read-warden-config"
	faultDriverFirst       = "driver-before-own-table"
	faultWrongType         = "accept-wrong-type"
	faultReapConfigGone    = "reap-fails-config-gone"
	faultAcceptCase        = "accept-another-case"
	faultAcceptRelayValue  = "accept-any-relay-value"
	// faultOneVMKey lists relay_memory_mb without relay_cpus.
	faultOneVMKey       = "one-relay-vm-key"
	faultUnknownOSShape = "unknown-os-relay-shape"
	// The three faults of images by name: a listed image of a system that is not
	// in image_os, a probe that prepares the image, and image_pending taken for
	// an invalid request.
	faultImageOS      = "image-of-another-os"
	faultImageProbe   = "image-probe-prepares"
	faultImagePending = "refuse-image-pending"
	// The four faults of the statement: a guest with no architecture, a
	// program given as a path, the platform of another build, and a URL that
	// names no host.
	faultPartGuest       = "guest-not-in-full"
	faultExternalPath    = "external-path"
	faultAnotherHost     = "another-host"
	faultNoURLHost       = "instructions-without-host"
	faultNoTeardown      = "no-teardown"
	faultIgnoreEOF       = "ignore-end-of-input"
	faultDieClosedStderr = "die-on-closed-stderr"
	faultReapNoLook      = "reap-without-looking"
	// faultOrphanAlive: run leaves a child that names the build, which
	// outlives a killed driver, and clean counts that child as a sign that
	// the build lives, as the container driver's scan once counted any
	// process that named a build.
	faultOrphanAlive = "orphan-counts-as-alive"
	// faultChangeCertificate writes to the relay's certificate in
	// diagnostics_dir, which is the orchestrator's (DRV-92).
	faultChangeCertificate = "change-certificate"
	// faultAcceptGuest accepts a guest the fake does not list, in a probe and
	// in a build; faultAcceptGuestBuild in a build only.
	faultAcceptGuest      = "accept-unlisted-guest"
	faultAcceptGuestBuild = "accept-unlisted-guest-in-build"
	// faultGuestInternal refuses a listed guest with an internal error.
	faultGuestInternal = "listed-guest-internal-error"
	// faultReportLinux reports linux in relay-started whatever was asked.
	faultReportLinux = "report-linux-guest"
)

// fault is the fault this process plays, or "".
var fault = os.Getenv("WARDEN_FAKE_FAULT")
