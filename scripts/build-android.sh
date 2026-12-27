#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
out=${1:-build}
mkdir -p "$out" .mygo
out=$(cd "$out" && pwd)
stage=$(mktemp -d "$out/.android.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT

# MyGo beta.16 uses name for both the Android label and desktop filenames.
# Keep the desktop update paths intact and reuse the desktop display name.
jq -e '.name = .windows.displayName | select(.name != "" and .name == .macos.infoPlist.CFBundleDisplayName)' \
    mygo.json > "$stage/mygo.json"
cp -R go.mod go.sum cmd internal locales assets resources "$stage/"
# beta.16 hard-codes the floating Android refresh disc. Reuse its
# spring in the isolated build only, leaving the shared module untouched.
mygo_dir=$(go mod download -json github.com/egoist/mygo | jq -er .Dir)
cp -R "$mygo_dir" "$stage/mygo"
chmod -R u+w "$stage/mygo"
patch -s -F 0 -d "$stage/mygo" -p1 < scripts/mygo-android-refresh.patch
# The CLI embeds the Kotlin host. Build it from the same isolated copy.
patch -s -F 0 -d "$stage/mygo" -p1 < scripts/mygo-android-navigation.patch
go build -C "$stage/mygo" -o "$stage/mygo-android" ./cmd/mygo
(cd "$stage" && go mod edit -replace=github.com/egoist/mygo=./mygo)
printf '\nfunc init() { ui.PullIndicator = drawRefresh }\n' >> "$stage/cmd/desktop/refresh_android.go"
ln -s "$PWD/.mygo" "$stage/.mygo"
if [ -n "${REGISTRY_SNAPSHOT_DIR:-}" ]; then
    cp "$REGISTRY_SNAPSHOT_DIR/registry-snapshot.zip" "$stage/cmd/desktop/"
fi
"$stage/mygo-android" build -platform android -o "$out" "$stage"
