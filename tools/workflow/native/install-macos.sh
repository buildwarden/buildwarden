#!/usr/bin/env bash
# shellcheck disable=SC2015 # ok/warn always succeed, so A && ok || bad is safe here
# Installs, checks or removes the scheduled native session on a Mac (FLOW-09).
#
#   tools/workflow/native/install-macos.sh check     [machine]   # report only; changes nothing
#   tools/workflow/native/install-macos.sh install   [machine] [HH:MM]
#   tools/workflow/native/install-macos.sh uninstall
#
# machine defaults to macbook (hosts.yaml on the workflow branch); HH:MM is
# local time and defaults to 04:40, after the cloud tick at 02:55 Pacific. Run
# it from the dedicated checkout the session will use, never from a working
# copy you edit: every run resets that checkout to origin/main.
set -uo pipefail

cmd="${1:-check}"
machine="${2:-macbook}"
at="${3:-04:40}"
repo="$(cd "$(dirname "$0")/../../.." && pwd)"
label=com.buildwarden.native-tick
plist="$HOME/Library/LaunchAgents/$label.plist"
state="$HOME/Library/Application Support/buildwarden-native"
# The wrapper's PATH (native-tick.sh): ~/.local/bin, rustup's proxies, mise, Homebrew.
export PATH="$HOME/.local/bin:/opt/homebrew/opt/rustup/bin:$HOME/.cargo/bin:$HOME/.local/share/mise/shims:/opt/homebrew/bin:/usr/local/bin:$PATH"

problems=0
ok() { printf '  ok    %s\n' "$*"; }
bad() { printf '  FAIL  %s\n' "$*"; problems=$((problems + 1)); }
warn() { printf '  warn  %s\n' "$*"; }

# served_hosts prints the host names hosts.yaml gives machine $2, one per
# line, from a "hosts: [a, b]" line under its "- name:" entry in $1.
served_hosts() {
	printf '%s\n' "$1" | awk -v m="$2" '
		$1 == "-" && $2 == "name:" { mine = ($3 == m); next }
		mine && $1 == "hosts:" {
			sub(/^[^[]*\[/, ""); sub(/\].*$/, ""); n = split($0, h, ",")
			for (i = 1; i <= n; i++) { gsub(/ /, "", h[i]); if (h[i] != "") print h[i] }
			mine = 0
		}'
}

# finch_vm sets finch_state to the trimmed stdout of finch vm status, or
# failed, asking finch once per run. It is the only finch command the check
# runs: finch info and finch version start a stopped VM (finch v1.19.0), and
# a check that starts it reports a state it made itself
# (docs/design/install-check-finch-vm-stopped.md).
finch_state=""
finch_vm() {
	[ -n "$finch_state" ] && return 0
	local out
	if out=$(finch vm status 2>/dev/null); then
		out="${out#"${out%%[![:space:]]*}"}"
		finch_state="${out%"${out##*[![:space:]]}"}"
	else
		finch_state=failed
	fi
	return 0
}

# finch_hint warns, for host $1, that finch's VM is not running and names
# the command that fixes it; the check itself never runs that command.
finch_hint() {
	case "$finch_state" in
	Stopped) warn "finch's VM is Stopped (finch vm status; this check does not start it): finch vm start ($1)" ;;
	Nonexistent) warn "finch has no VM (finch vm status: Nonexistent): finch vm init ($1)" ;;
	failed) warn "finch vm status failed: run it to see why ($1)" ;;
	*) warn "finch's VM is '$finch_state' (finch vm status) ($1)" ;;
	esac
}

# api_key_check reports whether security can read the API key native-tick.sh
# gives claude, from the same keychain item, without a dialog. The value goes
# to /dev/null: reading it, not only finding the item, raises an access
# dialog now, attended, rather than at a scheduled run no one answers
# (docs/design/native-wrapper-api-key-auth.md). A missing key is a warn.
key_svc="${BW_KEYCHAIN_SERVICE:-com.buildwarden.native-tick}"
key_acct="${BW_KEYCHAIN_ACCOUNT:-anthropic-api-key}"
key_fix="security add-generic-password -s $key_svc -a $key_acct -w"
api_key_missing=""
api_key_check() {
	if security find-generic-password -s "$key_svc" -a "$key_acct" -w >/dev/null 2>&1 </dev/null; then
		ok "API key in the login keychain (service $key_svc, account $key_acct)"
	else
		api_key_missing=1
		warn "no readable API key in the login keychain (service $key_svc, account $key_acct): scheduled runs stop before claude starts; add it with $key_fix"
	fi
}

# plist_env prints the plist's EnvironmentVariables entry holding the
# keychain item's names set at install time, so launchd's run reads the item
# the check read, or nothing when neither is set. They are names, not
# secrets; the key itself is never written here.
plist_env() {
	local vars="" v
	for v in BW_KEYCHAIN_SERVICE BW_KEYCHAIN_ACCOUNT; do
		[ -n "${!v:-}" ] || continue
		vars="$vars<key>$v</key><string>$(xml_escape "${!v}")</string>"
	done
	[ -z "$vars" ] || printf '  <key>EnvironmentVariables</key>\n  <dict>%s</dict>\n' "$vars"
}

xml_escape() {
	local s=${1//&/&amp;}
	s=${s//</&lt;}
	printf '%s' "${s//>/&gt;}"
}

check_host() {
	case "$1" in
	macos-vz)
		command -v codesign >/dev/null && ok "codesign (macos-vz entitlement)" ||
			bad "no codesign: install the Xcode command line tools"
		;;
	macos-qemu | qemu-any)
		command -v qemu-system-aarch64 >/dev/null && ok "qemu ($1)" ||
			warn "no qemu-system-aarch64: $1 work will fail"
		;;
	macos-finch)
		if ! command -v finch >/dev/null; then
			warn "no finch: macos-finch work will fail"
		elif finch_vm && [ "$finch_state" = Running ]; then
			ok "finch, VM Running (macos-finch)"
		else
			finch_hint macos-finch
		fi
		;;
	container-any)
		local r rt=""
		for r in docker podman; do
			command -v "$r" >/dev/null && "$r" info >/dev/null 2>&1 && { rt=$r; break; }
		done
		if [ -z "$rt" ] && command -v finch >/dev/null; then
			finch_vm
			[ "$finch_state" = Running ] && rt=finch
		fi
		if [ -n "$rt" ]; then
			ok "container runtime: $rt (container-any)"
		elif command -v finch >/dev/null; then
			finch_hint container-any
		else
			warn "no working docker/podman/finch: container-any work will fail"
		fi
		;;
	*) warn "no check for host $1 on macOS" ;;
	esac
}

# check_clones runs wf native -check, built from this checkout, on the
# workflow branch as origin has it: each clone of a repository hosts.yaml
# lists for the machine is at .dev/checkouts/<owner>/<repo>, names that
# repository and is clean, it and the checkout have Entire's git hooks
# (FLOW-18), and each profile file's toolchain_check and the native.check of
# each host the machine serves pass (LOOP-05). A missing clone is reported
# with the command for the owner; nothing is cloned.
check_clones() {
	local tmp
	tmp=$(mktemp -d)
	if (cd "$repo/tools/workflow" && go build -o "$tmp/wf" ./cmd/wf) 2>/dev/null &&
		mkdir -p "$tmp/state" && git -C "$repo" archive origin/workflow | tar -x -C "$tmp/state"; then
		"$tmp/wf" native -check -state "$tmp/state" -repo "$repo" -machine "$machine" &&
			ok "clones and profiles (wf native -check)" || bad "wf native -check: see above"
	else
		bad "could not build wf or read origin/workflow for the clone check"
	fi
	rm -rf "$tmp"
}

check() {
	echo "Checking $repo for machine $machine"
	[ "$(uname -s)/$(uname -m)" = Darwin/arm64 ] && ok "macOS arm64 ($(sw_vers -productVersion))" ||
		bad "not macOS arm64: $(uname -s)/$(uname -m)"
	# jq: flow18-check.sh, run at the start of every session.
	for t in git go make jq claude; do
		command -v "$t" >/dev/null && ok "$t: $(command -v "$t")" || bad "$t not on PATH"
	done
	if command -v go >/dev/null; then
		want=$(awk '/^go /{print $2}' "$repo/tools/workflow/go.mod")
		(cd "$repo/tools/workflow" && go version >/dev/null 2>&1) &&
			ok "go builds tools/workflow (needs $want)" || bad "go cannot build tools/workflow (needs $want)"
	fi
	if command -v claude >/dev/null; then
		auth=$(claude auth status 2>/dev/null)
		# Matched in the shell, not by a pipe into grep -q, which exits 141
		# under pipefail when grep stops reading early.
		logged_in='"loggedIn": *true'
		if [[ $auth =~ $logged_in ]]; then
			ok "claude is logged in"
		elif [ -n "$auth" ]; then
			bad "claude is not logged in: run 'claude' once and sign in"
		else
			warn "could not read 'claude auth status': make sure claude is logged in"
		fi
	fi
	api_key_check
	# The version matters: the Claude Code hooks in .claude/settings.json are
	# what that version's `entire agent add claude-code` writes.
	command -v entire >/dev/null &&
		ok "entire: sessions will be recorded (FLOW-18); $(entire --version 2>/dev/null | sed -n 1p)" ||
		warn "entire not installed: sessions will not be recorded (FLOW-18)"
	url=$(git -C "$repo" remote get-url origin 2>/dev/null)
	case "$url" in
	*buildwarden/buildwarden.git | *buildwarden/buildwarden) ok "origin is $url" ;;
	*) bad "origin is '$url', want buildwarden/buildwarden" ;;
	esac
	[ -z "$(git -C "$repo" status --porcelain --untracked-files=no)" ] && ok "checkout is clean" ||
		bad "checkout has local changes; use a dedicated clone"
	# The one route by which a session pushes a feature branch (FLOW-17).
	[ -x "$repo/tools/workflow/native/native-push.sh" ] && ok "native-push.sh is executable" ||
		bad "tools/workflow/native/native-push.sh is missing or not executable"
	git -C "$repo" fetch -q origin workflow && ok "can fetch origin" || bad "cannot fetch origin"
	git -C "$repo" push --dry-run -q origin "refs/remotes/origin/workflow:refs/heads/workflow" 2>/dev/null &&
		ok "can push the workflow branch" || bad "cannot push the workflow branch (credentials?)"
	free_gb=$(df -Pk "$repo" | awk 'NR==2 {print int($4/1024/1024)}')
	[ "$free_gb" -ge 40 ] && ok "${free_gb}G free" || warn "${free_gb}G free; runs skip below 40G (BW_MIN_FREE_GB)"
	# Check only the capabilities hosts.yaml gives this machine.
	served=$(served_hosts "$(git -C "$repo" show origin/workflow:hosts.yaml 2>/dev/null)" "$machine")
	if [ -n "$served" ]; then
		ok "hosts.yaml: $machine serves $(printf '%s' "$served" | paste -sd, - | sed 's/,/, /g')"
		for h in $served; do check_host "$h"; done
	else
		bad "hosts.yaml on origin/workflow has no machine $machine (or no hosts for it)"
	fi
	check_clones
	if [ -f "$plist" ]; then ok "installed: $plist"; else warn "not installed yet"; fi
	sched=$(pmset -g sched 2>/dev/null)
	case $(printf '%s' "$sched" | tr '[:upper:]' '[:lower:]') in
	*wake*) ok "a scheduled wake is set" ;;
	*) warn "no scheduled wake: sudo pmset repeat wakeorpoweron MTWRFSU ${wake:-04:35}:00" ;;
	esac
	[ $problems -eq 0 ] && echo "Ready." || echo "$problems problem(s)."
}

install() {
	h=${at%%:*}
	m=${at##*:}
	h=$((10#$h))
	m=$((10#$m))
	t=$(((h * 60 + m + 1435) % 1440)) # five minutes earlier
	wake=$(printf '%02d:%02d' $((t / 60)) $((t % 60)))
	check || true
	[ $problems -eq 0 ] || { echo "Fix the problems above first."; exit 1; }
	mkdir -p "$(dirname "$plist")" "$state"
	cat >"$plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$label</string>
  <key>ProgramArguments</key>
  <array>
    <string>/bin/bash</string>
    <string>$repo/tools/workflow/native/native-tick.sh</string>
    <string>$machine</string>
  </array>
  <key>StartCalendarInterval</key>
  <dict><key>Hour</key><integer>$h</integer><key>Minute</key><integer>$m</integer></dict>
  <key>StandardOutPath</key><string>$state/launchd.log</string>
  <key>StandardErrorPath</key><string>$state/launchd.log</string>
  <key>ProcessType</key><string>Background</string>
  <key>LowPriorityIO</key><false/>
$(plist_env)</dict>
</plist>
PLIST
	launchctl bootout "gui/$(id -u)/$label" 2>/dev/null || true
	launchctl bootstrap "gui/$(id -u)" "$plist"
	echo "Installed $label: daily at $at for machine $machine (a missed slot runs on wake)."
	echo "Logs: $state/logs/"
	echo "To wake the Mac for it (needs your password):"
	echo "  sudo pmset repeat wakeorpoweron MTWRFSU $wake:00"
	[ -z "$api_key_missing" ] || {
		echo "Scheduled runs need the Anthropic API key in the login keychain (security prompts for it):"
		echo "  $key_fix"
	}
	echo "Try one run now: launchctl kickstart gui/$(id -u)/$label"
	echo "  or, ignoring the gate: BW_FORCE=1 $repo/tools/workflow/native/native-tick.sh $machine"
}

# Sourced, as native_test.go does, the script runs no subcommand.
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
	case "$cmd" in
	check) check; [ $problems -eq 0 ] ;;
	install) install ;;
	uninstall)
		launchctl bootout "gui/$(id -u)/$label" 2>/dev/null || true
		rm -f "$plist"
		echo "Removed $label. Logs and the gate stamp stay in $state; any pmset repeat stays until 'sudo pmset repeat cancel'."
		;;
	*) echo "usage: install-macos.sh check|install|uninstall [machine] [HH:MM]"; exit 2 ;;
	esac
fi
