#!/bin/sh
set -eu
hook="$(dirname "$0")/pretooluse.py"
fail=0
check() {
	out="$(printf '%s' "$2" | "$hook")"
	case "$1:$out" in
	deny:*'"deny"'*|allow:) ;;
	*) echo "pretooluse: want $1 for $2, got: $out"; fail=1 ;;
	esac
}
check deny '{"tool_name":"Bash","tool_input":{"command":"pkill -f xcodebuild"}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"make app; sudo killall Clubmate"}}'
check allow '{"tool_name":"Bash","tool_input":{"command":"kill $(cat build/app.pid) && grep -rn pkill scripts"}}'
check allow '{"tool_name":"Bash","tool_input":{"command":"grep -rnE \"\\\\b(pkill|killall)\\\\b\" scripts"}}'
check allow '{"tool_name":"Bash","tool_input":{"command":"git commit -m \"fix: no (pkill) here\""}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"X=1 /usr/bin/pkill -f make"}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"echo $(killall -9 xcodebuild)"}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"pkill -f x # don'"'"'t"}}'
check allow '{"tool_name":"Bash","tool_input":{"command":"cat > f <<EOF\npkill -f x\nEOF\nmake app"}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"cat > f <<'"'"'EOF'"'"'\nbody\nEOF\nkillall Foo"}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"# stop the build\npkill -f xcodebuild"}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"make app # don'"'"'t wait\nkillall Clubmate"}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"echo a#b; pkill -f make"}}'
check allow '{"tool_name":"Bash","tool_input":{"command":"make app # then pkill by hand"}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"true # it'"'"'s\npkill -f x\necho '"'"'ok'"''"'"}}'
check allow '{"tool_name":"Bash","tool_input":{"command":"echo '"'"'# not a comment'"'"' ${#x}"}}'
check deny '{"tool_name":"Bash","tool_input":{"command":"echo $'"'"'a\\'"'"' # '"'"'\npkill -f x"}}'
check allow '{"tool_name":"Agent","tool_input":{"prompt":"edit"}}'
check deny '{"tool_name":"Agent","tool_input":{"subagent_type":"claude","prompt":"edit"}}'
check deny '{"tool_name":"Agent","tool_input":{"subagent_type":"fork","prompt":"edit"}}'
check allow '{"tool_name":"Agent","tool_input":{"subagent_type":"Explore","prompt":"find"}}'
check deny '{"tool_name":"Agent","tool_input":{"subagent_type":["fork"],"prompt":"edit"}}'
exit $fail
