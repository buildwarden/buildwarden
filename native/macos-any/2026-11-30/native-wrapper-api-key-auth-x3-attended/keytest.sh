#!/bin/bash
# x3 cases 3-4: the wrapper's api_key under launchd, then claude on the key with no OAuth login reachable.
set -u
export PATH=/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin
unset ANTHROPIC_API_KEY
[ -n "${1:-}" ] && export BW_KEYCHAIN_ACCOUNT="$1"
stop() { echo "stop: $1"; exit 1; }
eval "$(sed -n '/^api_key() {/,/^}/p' /Users/jeff/src/buildwarden-native/tools/workflow/native/native-tick.sh)"
echo "job: $(date -u +%FT%TZ) uid $(id -u), parent launchd: $(ps -o comm= -p $PPID)"
api_key
cfg=$(mktemp -d)
ANTHROPIC_API_KEY="$key" CLAUDE_CONFIG_DIR="$cfg" claude -p "Reply with the single word ok" --max-turns 1 </dev/null
echo "claude exit $?"
rm -rf "$cfg"
