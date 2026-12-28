#!/bin/sh
# Linux/amd64 and Android/x86_64 select the same generated modernc libc.
# Exercise its SQLite journal cleanup in the actual staging module.
set -eu
cd "$1"
test "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" = linux/amd64
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
CGO_ENABLED=0 go test -c -o "$tmp/store.test" ./internal/store
blocked=access,chmod,chown,mkdir,rmdir,unlink,futimesat,utimes
strace -f -qq -e signal=none -e trace="$blocked,unlinkat" -o "$tmp/calls" \
    "$tmp/store.test" -test.run '^Test(MigrateV1AndReopen|HistoryAndRemovalAcrossRestart|MobileOwnershipAndAtomicGrant)$'
if grep -E "[[:space:]]($(echo "$blocked" | tr ',' '|'))\\(" "$tmp/calls" >&2; then
    echo 'SQLite used a legacy syscall forbidden on Android x86_64' >&2
    exit 1
fi
grep -q 'unlinkat(.*-journal"' "$tmp/calls" || {
    echo 'SQLite journal cleanup was not exercised' >&2
    exit 1
}
