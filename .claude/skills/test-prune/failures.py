import argparse
import collections
import glob
import json
import os
import re
import subprocess
import sys

TEST_CMD = re.compile(r"\bgo test\b|\bmake (test|mac-ui-test|companion-ui-test|document-test|store-contract)\b|gotestsum|xcodebuild\b.*\btest\b|swift test")
GO_FAIL = re.compile(r"--- FAIL: (Test\w+)")
GO_PASS = re.compile(r"--- PASS: (Test\w+)")
GO_TIME = re.compile(r"--- PASS: (Test\w+) \(([\d.]+)s\)")
XC_TIME = re.compile(r"Test Case '-\[\S+ (test\w+)\]' passed \(([\d.]+) seconds\)")
MASS = 10
XC = re.compile(r"Test Case '-\[\S+ (test\w+)\]' (passed|failed)")
OK_PKG = re.compile(r"^ok\s+(\S+)", re.M)
EDIT_TOOLS = {"Edit", "Write", "MultiEdit", "NotebookEdit"}
SHELL_EDIT = re.compile(r"\bsed -i|\bperl -\w*i|\bgit (checkout|switch|rebase|merge|pull|stash|reset|cherry-pick|am|apply|restore)\b|>\s*\S+\.(go|swift|json|lua|js|ts|py|sh|css|html)\b|\btee \S+\.(go|swift)\b")
REBUILD = re.compile(r"\bmake (app|build|companion)\b|xcodebuild\b(?!.*\btest\b)")


def repo_tests(root):
    files = subprocess.run(["git", "-C", root, "ls-files", "*_test.go", "*Tests*.swift"], capture_output=True, text=True).stdout.split()
    where = {}
    for f in files:
        try:
            text = open(os.path.join(root, f), encoding="utf-8", errors="replace").read()
        except OSError:
            continue
        for m in re.finditer(r"^func (Test\w+)\(|^\s*func (test\w+)\(\)", text, re.M):
            where.setdefault(m.group(1) or m.group(2), f)
    return where


def rel(path, repo_name):
    path = path.replace("\\", "/")
    m = re.search(r"/\.worktrees/[^/]+/(.*)$", path)
    if m:
        return m.group(1)
    i = path.find("/" + repo_name + "/")
    return path[i + len(repo_name) + 2:] if i >= 0 else path


def text_of(content):
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(b.get("text", "") for b in content if isinstance(b, dict))
    return ""


def events(path, repo_name):
    uses = {}
    out = []
    with open(path, encoding="utf-8", errors="replace") as fh:
        for line in fh:
            try:
                rec = json.loads(line)
            except ValueError:
                continue
            content = (rec.get("message") or {}).get("content")
            if not isinstance(content, list):
                continue
            for b in content:
                if not isinstance(b, dict):
                    continue
                if b.get("type") == "tool_use":
                    uses[b.get("id")] = b
                    if b.get("name") in EDIT_TOOLS:
                        p = (b.get("input") or {}).get("file_path") or (b.get("input") or {}).get("notebook_path") or ""
                        out.append(("edit", rel(p, repo_name), rec.get("timestamp")))
                elif b.get("type") == "tool_result":
                    use = uses.get(b.get("tool_use_id")) or {}
                    if use.get("name") != "Bash":
                        continue
                    cmd = (use.get("input") or {}).get("command", "")
                    if not TEST_CMD.search(cmd):
                        if REBUILD.search(cmd):
                            out.append(("edit", "!rebuild", rec.get("timestamp")))
                        elif SHELL_EDIT.search(cmd) and "git commit" not in cmd:
                            out.append(("edit", "?shell", rec.get("timestamp")))
                        continue
                    out.append(("run", cmd, text_of(b.get("content")), rec.get("timestamp")))
    return out


def parse_run(cmd, text):
    failed = set(GO_FAIL.findall(text))
    passed = set(GO_PASS.findall(text))
    for name, state in XC.findall(text):
        (failed if state == "failed" else passed).add(name)
    ok = set(OK_PKG.findall(text))
    if "TEST SUCCEEDED" in text or "Test Suite 'All tests' passed" in text:
        ok.add("*xcode")
    return failed, passed - failed, ok


def passes(name, test_file, cmd, failed, passed, ok):
    if name in passed:
        return True
    if name in failed or not test_file:
        return False
    if test_file.endswith(".swift"):
        pkg_ok = "*xcode" in ok
    else:
        d = os.path.dirname(test_file)
        pkg_ok = any(p == d or p.endswith("/" + d) for p in ok)
    return pkg_ok and (name in cmd or "-run" not in cmd)


def same(p, test_file):
    return bool(test_file) and (p == test_file or p.endswith("/" + test_file))


def classify(test_file, before, between):
    is_test = lambda p: p.endswith("_test.go") or "Tests" in p or "/testdata/" in p or "/testutil/" in p
    if any(same(p, test_file) for p in before):
        return "expected"
    if not between:
        return "flaky"
    if set(between) == {"!rebuild"}:
        return "stale-build"
    own = any(same(p, test_file) for p in between)
    code = [p for p in between if p[0] not in "!?" and not is_test(p)]
    shell = "?shell" in between
    if own and not code and not shell:
        return "test-followed"
    if code and not own and not shell:
        return "caught"
    return "mixed"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--root", default=".")
    ap.add_argument("--logs", default=os.path.expanduser("~/.claude/projects"))
    ap.add_argument("--since", default="")
    ap.add_argument("--json", action="store_true")
    ap.add_argument("--times", action="store_true")
    args = ap.parse_args()
    common = subprocess.run(["git", "-C", args.root, "rev-parse", "--path-format=absolute", "--git-common-dir"], capture_output=True, text=True).stdout.strip()
    root = os.path.dirname(common) if common else os.path.abspath(args.root)
    repo_name = os.path.basename(root)
    times = collections.defaultdict(list)
    where = repo_tests(root)
    paths = [p for p in glob.glob(os.path.join(args.logs, "*" + repo_name + "*", "*.jsonl"))]
    rows = collections.defaultdict(lambda: collections.Counter())
    cases = collections.defaultdict(list)
    for path in sorted(paths):
        evs = events(path, repo_name)
        session = os.path.basename(path)[:8]
        edits_so_far = []
        open_fails = {}
        for i, ev in enumerate(evs):
            if ev[0] == "edit":
                edits_so_far.append(ev[1])
                for name in open_fails:
                    open_fails[name][1].append(ev[1])
                continue
            _, cmd, text, ts = ev
            if args.since and (ts or "") < args.since:
                continue
            failed, passed, ok = parse_run(cmd, text)
            for name, sec in GO_TIME.findall(text) + XC_TIME.findall(text):
                times[name].append(float(sec))
            for name in list(open_fails):
                if passes(name, where.get(name), cmd, failed, passed, ok):
                    before, between, start, mass = open_fails.pop(name)
                    kind = "mass" if mass else classify(where.get(name), before, between)
                    rows[name][kind] += 1
                    cases[name].append({"session": session, "at": start, "kind": kind, "edited": sorted(set(between))[:8]})
            for name in failed:
                if name not in open_fails:
                    open_fails[name] = (list(edits_so_far), [], ts, len(failed) > MASS)
        for name, (_, _, start, _) in open_fails.items():
            rows[name]["unresolved"] += 1
            cases[name].append({"session": session, "at": start, "kind": "unresolved", "edited": []})
    median = lambda xs: sorted(xs)[len(xs) // 2] if xs else ""
    if args.times:
        print("test\tfile\tmedian_s\truns")
        for name in sorted(times, key=lambda n: -median(times[n])):
            if name in where:
                print(f"{name}\t{where[name]}\t{median(times[name])}\t{len(times[name])}")
        return
    if args.json:
        json.dump({n: {"file": where.get(n), "counts": dict(c), "median_s": median(times[n]), "cases": cases[n]} for n, c in rows.items()}, sys.stdout, indent=1)
        return
    kinds = ["caught", "flaky", "stale-build", "expected", "test-followed", "mixed", "mass", "unresolved"]
    print("test\tfile\t" + "\t".join(kinds) + "\tmedian_s")
    for name, c in sorted(rows.items(), key=lambda kv: (-kv[1]["caught"], -sum(kv[1].values()))):
        print(name + "\t" + (where.get(name) or "(gone)") + "\t" + "\t".join(str(c[k]) for k in kinds) + "\t" + str(median(times[name])))


if __name__ == "__main__":
    main()
