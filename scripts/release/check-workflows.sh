#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
DIR="$ROOT/.github/workflows"
CI="$DIR/ci.yml"
RELEASE="$DIR/release.yml"
HOSTED=" ubuntu-latest ubuntu-slim ubuntu-22.04 ubuntu-22.04-arm ubuntu-24.04 ubuntu-24.04-arm ubuntu-26.04 ubuntu-26.04-arm macos-latest macos-latest-large macos-14 macos-14-large macos-14-xlarge macos-15 macos-15-intel macos-15-large macos-15-xlarge macos-26 macos-26-intel macos-26-large macos-26-xlarge xcode-27 xcode-27-xlarge windows-latest windows-2022 windows-2025 windows-2025-vs2026 windows-11-arm windows-11-vs2026-arm "

fail() {
  echo "error: $*" >&2
  exit 1
}

for tool in actionlint yq; do
  command -v "$tool" >/dev/null || fail "$tool not found: brew install actionlint yq"
done

for f in "$CI" "$RELEASE"; do
  [[ -f "$f" ]] || fail "${f#"$ROOT"/} not found"
done

actionlint -ignore 'label "xcode-27" is unknown' "$DIR"/*.yml

[[ "$(yq -o=json -I=0 '.on | keys' "$RELEASE")" == '["workflow_dispatch"]' ]] || fail "release.yml must trigger on workflow_dispatch only: ship-local.sh pushes tags too, and a tag push must not publish"
[[ "$(yq '[.jobs[].steps[] | .run // ""] | map(select(contains("refs/tags/v*"))) | length' "$RELEASE")" -ge 1 ]] || fail "release.yml must refuse a ref that is not a v* tag"
[[ "$(yq '.on | has("push")' "$CI")" == false ]] || fail "ci.yml must not run on push: it takes the macOS runners that releases and PRs wait for"
[[ "$(yq '[.jobs[] | .environment | select(tag == "!!map") |= .name] | all_c(. == "release")' "$RELEASE")" == true ]] || fail "release.yml jobs must use environment release"

step_index() {
  yq "[.jobs[].steps[] | .run // \"\"] | to_entries | map(select(.value | contains(\"$1\"))) | .[0].key // -1" "$RELEASE"
}
BUILD_STEP="$(step_index scripts/release/build.sh)"
IMPORT_STEP="$(step_index 'security import')"
DMG_STEP="$(step_index scripts/release/dmg.sh)"
DELETE_STEP="$(step_index delete-keychain)"
((BUILD_STEP >= 0 && IMPORT_STEP > BUILD_STEP)) || fail "release.yml must import the signing certificate after build.sh"
((DMG_STEP >= 0 && DELETE_STEP > DMG_STEP)) || fail "release.yml must delete the keychain after dmg.sh"
NOTARIZE_STEP="$(step_index scripts/release/notarize.sh)"
DELTAS_STEP="$(step_index scripts/release/deltas.sh)"
APPCAST_STEP="$(step_index scripts/release/appcast.sh)"
((NOTARIZE_STEP >= 0 && DELTAS_STEP > NOTARIZE_STEP && APPCAST_STEP > DELTAS_STEP)) || fail "release.yml must run deltas.sh after notarize.sh and before appcast.sh"
WAIT_CI_STEP="$(step_index scripts/release/wait-ci.sh)"
PUBLISH_STEP="$(step_index 'gh release create')"
((WAIT_CI_STEP >= 0 && PUBLISH_STEP > WAIT_CI_STEP)) || fail "release.yml must wait for ci before gh release create"
[[ "$(yq '.jobs[].steps[] | select((.run // "") | contains("gh release create")) | .run' "$RELEASE")" == *dist/deltas.tsv* ]] || fail "release.yml must upload the delta updates in dist/deltas.tsv"
[[ "$(yq '.jobs[].steps[] | select((.run // "") | contains("delete-keychain")) | .if' "$RELEASE")" == 'always()' ]] || fail "release.yml must delete the keychain with if: always()"

for f in "$DIR"/*.yml; do
  triggers="$(yq '(.on | select(tag == "!!map") | keys | .[]), (.on | select(tag == "!!seq") | .[]), (.on | select(tag == "!!str"))' "$f")"
  grep -qx 'pull_request' <<<"$triggers" || continue
  while IFS= read -r label; do
    [[ "$HOSTED" == *" ${label//\"/} "* && "$label" == \"*\" ]] || fail "${f#"$ROOT"/} runs pull_request jobs on non-GitHub-hosted runner $label"
  done < <(yq -o=json -I=0 '.jobs[].runs-on' "$f")
done

if grep -n 'secrets\.' "$CI"; then
  fail "ci.yml must not reference secrets"
fi

if grep -n 'pull_request_target' "$DIR"/*.yml; then
  fail "workflows must not use pull_request_target"
fi

if grep -nE '^[[:space:]-]*uses:' "$DIR"/*.yml | grep -vE 'uses:[[:space:]]*[^@[:space:]]+@[0-9a-f]{40}[[:space:]]*$'; then
  fail "actions must be pinned by full commit sha"
fi

echo "workflows ok"
