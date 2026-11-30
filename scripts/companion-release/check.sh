#!/bin/bash
set -euo pipefail

[ $# -eq 3 ] || { echo "usage: $0 <ipa> <version> <build>" >&2; exit 2; }
ipa=$1 version=$2 build=$3

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
ditto -x -k "$ipa" "$work"
app=$(ls -d "$work"/Payload/*.app)
plist=$app/Info.plist
fail=0

check() {
    if [ "$2" = "$3" ]; then
        echo "ok    $1: $2"
    else
        echo "FAIL  $1: got '$2', want '$3'"
        fail=1
    fi
}

check "version" "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$plist")" "$version"
check "build" "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "$plist")" "$build"
check "bundle name" "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleName' "$plist")" "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleDisplayName' "$plist")"
check "bundle id" "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$plist")" "com.clubmate.companion"
check "non-exempt encryption" "$(/usr/libexec/PlistBuddy -c 'Print :ITSAppUsesNonExemptEncryption' "$plist" 2>/dev/null || echo missing)" "false"
check "privacy manifest" "$([ -f "$app/PrivacyInfo.xcprivacy" ] && plutil -lint -s "$app/PrivacyInfo.xcprivacy" && echo present || echo missing)" "present"
check "aps-environment" "$(codesign -d --entitlements - --xml "$app" 2>/dev/null | plutil -extract aps-environment raw -o - - 2>/dev/null || echo missing)" "production"
check "get-task-allow" "$(codesign -d --entitlements - --xml "$app" 2>/dev/null | plutil -extract get-task-allow raw -o - - 2>/dev/null || echo absent)" "false"
check "debug-only code" "$(strings "$app/Companion" | grep -c 'DebugLaunch' || true)" "0"
check "app icon" "$([ -f "$app/Assets.car" ] && echo present || echo missing)" "present"

exit $fail
