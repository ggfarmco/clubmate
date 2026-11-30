#!/bin/bash
set -euo pipefail

usage() {
    cat <<EOF
usage: $0 archive|validate|upload

archive   archive a Release build and export an App Store IPA to build/companion-release/export
validate  archive, then check the IPA with App Store Connect (needs the API key)
upload    archive, validate, then upload the IPA to App Store Connect (needs the API key)

env:
  COMPANION_VERSION  marketing version, 1 to 3 integers (default 1.0.0)
  COMPANION_BUILD    build number that only goes up (default: commit count of HEAD)
  COMPANION_TEAM     Apple Developer team id (default 63N86DZ46V)
  ASC_KEY_PATH       App Store Connect API key (.p8), for validate and upload; optional for archive
  ASC_KEY_ID         its key id
  ASC_ISSUER_ID      its issuer id
EOF
    exit 2
}

[ $# -eq 1 ] || usage
action=$1
case $action in archive|validate|upload) ;; *) usage ;; esac

root=$(cd "$(dirname "$0")/../.." && pwd)
out=$root/build/companion-release
version=${COMPANION_VERSION:-1.0.0}
build=${COMPANION_BUILD:-$(git -C "$root" rev-list --count HEAD)}
team=${COMPANION_TEAM:-63N86DZ46V}

[[ $version =~ ^[0-9]+(\.[0-9]+){0,2}$ ]] || { echo "COMPANION_VERSION must be 1 to 3 integers, got $version" >&2; exit 1; }
[[ $build =~ ^[0-9]+(\.[0-9]+){0,2}$ ]] || { echo "COMPANION_BUILD must be 1 to 3 integers, got $build" >&2; exit 1; }

auth=()
if [ -n "${ASC_KEY_PATH:-}" ]; then
    : "${ASC_KEY_ID:?ASC_KEY_ID is required with ASC_KEY_PATH}" "${ASC_ISSUER_ID:?ASC_ISSUER_ID is required with ASC_KEY_PATH}"
    auth=(-authenticationKeyPath "$ASC_KEY_PATH" -authenticationKeyID "$ASC_KEY_ID" -authenticationKeyIssuerID "$ASC_ISSUER_ID")
elif [ "$action" != archive ]; then
    echo "$action needs ASC_KEY_PATH, ASC_KEY_ID and ASC_ISSUER_ID (App Store Connect › Users and Access › Integrations › Keys)" >&2
    exit 1
fi

rm -rf "$out"
mkdir -p "$out"
cd "$root/client"
xcodegen generate --spec companion.yml

xcodebuild archive -project Companion.xcodeproj -scheme Companion -configuration Release \
    -destination generic/platform=iOS -archivePath "$out/Companion.xcarchive" \
    -derivedDataPath "$root/build/CompanionReleaseData" \
    DEVELOPMENT_TEAM="$team" MARKETING_VERSION="$version" CURRENT_PROJECT_VERSION="$build" \
    -allowProvisioningUpdates ${auth[@]+"${auth[@]}"}

sed "s/TEAM_ID/$team/" "$root/scripts/companion-release/ExportOptions.plist" > "$out/ExportOptions.plist"
xcodebuild -exportArchive -archivePath "$out/Companion.xcarchive" -exportOptionsPlist "$out/ExportOptions.plist" \
    -exportPath "$out/export" -allowProvisioningUpdates ${auth[@]+"${auth[@]}"}

ipa=$(ls "$out"/export/*.ipa)
"$root/scripts/companion-release/check.sh" "$ipa" "$version" "$build"

if [ "$action" = archive ]; then
    echo "$ipa"
    exit 0
fi

keys=$out/private_keys
trap 'rm -rf "$keys"' EXIT
mkdir -p "$keys"
cp "$ASC_KEY_PATH" "$keys/AuthKey_$ASC_KEY_ID.p8"
API_PRIVATE_KEYS_DIR=$keys xcrun altool --validate-app -f "$ipa" -t ios --apiKey "$ASC_KEY_ID" --apiIssuer "$ASC_ISSUER_ID"
[ "$action" = upload ] || exit 0
API_PRIVATE_KEYS_DIR=$keys xcrun altool --upload-app -f "$ipa" -t ios --apiKey "$ASC_KEY_ID" --apiIssuer "$ASC_ISSUER_ID"
