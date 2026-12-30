module github.com/buildwarden/buildwarden/tools/conformance/executor-initialize

go 1.26.3

tool github.com/buildwarden/buildwarden-specs/executor-initialize/cmd/bw-conformance-executor-initialize

require (
	github.com/BurntSushi/toml v1.6.0 // indirect
	github.com/buildwarden/buildwarden-specs/conformance v0.3.0-dev.11 // indirect
	github.com/buildwarden/buildwarden-specs/executor-initialize v0.1.1-0.20261230043651-144c4ab696ee // indirect
	github.com/google/btree v1.1.2 // indirect
	github.com/miekg/dns v1.1.73 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.2 // indirect
	golang.org/x/exp v0.0.0-20250711185948-6ae5c78190dc // indirect
	golang.org/x/net v0.57.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/text v0.40.0 // indirect
	golang.org/x/time v0.15.0 // indirect
	gvisor.dev/gvisor v0.0.0-20260907062237-d1e35511e5a4 // indirect
)

replace github.com/buildwarden/buildwarden-specs/conformance v0.3.0-dev.11 => github.com/buildwarden/buildwarden-specs/conformance v0.3.0-dev.10.0.20261230043651-144c4ab696ee
