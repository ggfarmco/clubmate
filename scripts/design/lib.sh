PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"

CATALOG="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)/design/registry/catalog.json"
MAC_BOARDS="$(jq -r '[.shots[] | select(.device == "mac") | .id] | join(" ")' "$CATALOG")"
PHONE_BOARDS="$(jq -r '[.shots[] | select(.device != "mac") | .id] | join(" ")' "$CATALOG")"

fail() {
  echo "$(basename "$0"): $*" >&2
  exit 1
}

main_checkout() {
  local common
  common="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)" || fail "$PWD is not in a git repo"
  dirname "$common"
}

run_key() {
  local key="${CLUBMATE_GRAPH_RUN:-${DESIGN_CHECK_RUN:-manual-$(today)}}"
  key="$(printf '%s' "$key" | tr 'A-Z_' 'a-z-' | tr -cd 'a-z0-9.-')"
  [[ -n "$key" ]] || fail "empty run key"
  printf '%s' "$key"
}

today() {
  printf '%s' "${DESIGN_CHECK_TODAY:-$(date +%F)}"
}

check_root() {
  printf '%s' "$(main_checkout)/.worktrees/design-check"
}

run_dir() {
  printf '%s/%s' "$(check_root)" "$(run_key)"
}

instance_name() {
  printf 'dc-%s' "$(run_key)" | cut -c1-64
}

sim_name() {
  printf 'cm-design-%s' "$(run_key)"
}

known_board() {
  case " $MAC_BOARDS $PHONE_BOARDS " in
    *" $1 "*) return 0 ;;
  esac
  return 1
}

mac_board() {
  case " $MAC_BOARDS " in
    *" $1 "*) return 0 ;;
  esac
  return 1
}

strip_clubmate_env() {
  local v
  for v in $(env | grep -o '^CLUBMATE_[A-Z0-9_]*' || true); do
    unset "$v"
  done
}
