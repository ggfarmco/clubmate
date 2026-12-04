#!/usr/bin/env python3
import json
import os
import re
import shlex
import sys

KILLERS = {"pkill", "killall"}
PREFIXES = {"sudo", "env", "xargs", "command", "exec", "nohup", "time", "nice"}
SEPARATORS = {";", "&", "&&", "|", "||", "(", ")", "\n"}
ASSIGNMENT = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*=")
READ_ONLY_AGENTS = {"Explore", "Plan", "web-fetch", "claude-code-guide", "feature-dev:code-explorer", "feature-dev:code-architect", "feature-dev:code-reviewer"}


HEREDOC = re.compile(r"<<(-?)\s*['\"]?([A-Za-z_][A-Za-z0-9_]*)['\"]?")


def without_heredocs(command):
    kept, ends = [], []
    for line in command.split("\n"):
        if ends:
            strip, word = ends[0]
            if (line.lstrip("\t") if strip else line) == word:
                ends.pop(0)
            continue
        kept.append(line)
        ends = [(dash == "-", word) for dash, word in HEREDOC.findall(line)]
    return "\n".join(kept)


def without_comments(command):
    out, quote, escaped, skipping = [], "", False, False
    for i, ch in enumerate(command):
        if skipping:
            if ch == "\n":
                skipping = False
                out.append(ch)
            continue
        if escaped:
            escaped = False
        elif ch == "\\" and quote != "'":
            escaped = True
        elif quote:
            if ch == quote:
                quote = ""
        elif ch in "'\"":
            quote = ch
        elif ch == "#" and (i == 0 or command[i - 1] in " \t\n;&|()"):
            skipping = True
            continue
        out.append(ch)
    return "".join(out)


def words(command):
    text = command.replace("$(", "; ").replace("`", " ; ").replace("\n", " ; ")
    lexer = shlex.shlex(text, posix=True, punctuation_chars=";&|()")
    lexer.whitespace_split = True
    lexer.commenters = ""
    try:
        return list(lexer)
    except ValueError:
        return re.findall(r"[;&|()]+|[^\s;&|()]+", text)


def killer(command):
    body = without_heredocs(command)
    return killer_in(without_comments(body)) or killer_in(body)


def killer_in(command):
    first = True
    for word in words(command):
        if word in SEPARATORS or set(word) <= set(";&|()"):
            first = True
            continue
        if not first:
            continue
        if word in PREFIXES or ASSIGNMENT.match(word) or word.startswith("-"):
            continue
        if os.path.basename(word) in KILLERS:
            return os.path.basename(word)
        first = False
    return ""


def reason(call):
    tool, args = call.get("tool_name", ""), call.get("tool_input") or {}
    if tool == "Bash":
        found = killer(args.get("command", ""))
        if found:
            return f"{found} stops every process that matches, also the xcodebuild and make runs of other sessions and the nightly graph. Stop your own run by its pid (from $! or a pid file)."
    if tool in ("Agent", "Task"):
        kind = args.get("subagent_type") or "general-purpose"
        if kind not in READ_ONLY_AGENTS:
            return f"The built-in {kind} subagent can edit files; in this repo edits, reviews and long work run as a Clubmate child: agents_new with a branch, kind and size, so it shows in the Agents tree. Read-only subagents (Explore, Plan, web-fetch, feature-dev explorers and reviewers) stay allowed."
    return ""


def main():
    try:
        why = reason(json.load(sys.stdin))
    except (ValueError, AttributeError):
        return
    if why:
        json.dump({"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": why}}, sys.stdout)


main()
