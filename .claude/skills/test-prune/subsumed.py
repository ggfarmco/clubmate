import argparse
import json
import os
import re
import subprocess
import sys
import tempfile


def run(cmd, **kw):
    return subprocess.run(cmd, capture_output=True, text=True, **kw)


def top_tests(binary, cwd):
    out = run([binary, "-test.list", ".*"], cwd=cwd).stdout.split()
    return [t for t in out if t.startswith("Test")]


def blocks(profile):
    got = set()
    with open(profile) as fh:
        next(fh, None)
        for line in fh:
            m = re.match(r"(\S+):(\d+\.\d+,\d+\.\d+) (\d+) (\d+)$", line.strip())
            if m and int(m.group(4)) > 0:
                got.add((m.group(1), m.group(2), int(m.group(3))))
    return got


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("pkg")
    ap.add_argument("--coverpkg", default="")
    ap.add_argument("--timeout", default="10m")
    args = ap.parse_args()
    work = tempfile.mkdtemp(prefix="subsumed-")
    binary = os.path.join(work, "pkg.test")
    build = ["go", "test", "-c", "-cover", "-covermode=set", "-o", binary]
    if args.coverpkg:
        build.append("-coverpkg=" + args.coverpkg)
    r = run(build + [args.pkg])
    if r.returncode != 0:
        sys.exit(r.stderr)
    pkg_dir = run(["go", "list", "-f", "{{.Dir}}", args.pkg]).stdout.strip()
    cover, cost, status = {}, {}, {}
    whole = run([binary, "-test.count=1", "-test.timeout=" + args.timeout, "-test.v"], cwd=pkg_dir).stdout
    shared = {t: float(x) for t, x in re.findall(r"^--- PASS: (Test\w+) \(([\d.]+)s\)", whole, re.M)}
    for t in top_tests(binary, pkg_dir):
        prof = os.path.join(work, t + ".out")
        r = run([binary, "-test.run", "^" + t + "$", "-test.count=1", "-test.timeout=" + args.timeout,
                 "-test.coverprofile=" + prof, "-test.v"], cwd=pkg_dir)
        m = re.search(r"--- (PASS|FAIL|SKIP): " + t + r" \(([\d.]+)s\)", r.stdout)
        status[t] = m.group(1) if m else "?"
        cost[t] = float(m.group(2)) if m else 0.0
        cover[t] = {(f, b) for f, b, _ in blocks(prof)} if os.path.exists(prof) else set()
    rows = []
    for t, c in cover.items():
        if status[t] != "PASS":
            continue
        if not c:
            rows.append({"test": t, "seconds": shared.get(t, cost[t]), "alone_s": cost[t], "blocks": 0, "unique_blocks": None, "subsumed_by": [], "note": "no in-process coverage: it drives a plugin process or another package"})
            continue
        supers = [u for u, d in cover.items() if u != t and status[u] == "PASS" and c <= d and (len(d) > len(c) or u < t)]
        others = set().union(*(d for u, d in cover.items() if u != t and status[u] == "PASS"))
        rows.append({
            "test": t,
            "seconds": shared.get(t, cost[t]),
            "alone_s": cost[t],
            "blocks": len(c),
            "unique_blocks": len(c - others),
            "subsumed_by": sorted(supers, key=lambda u: cost[u])[:3],
        })
    rows.sort(key=lambda r: (r["unique_blocks"] is not None, r["unique_blocks"] or 0, -r["seconds"]))
    json.dump({"pkg": args.pkg, "tests": len(cover), "not_passing": {t: s for t, s in status.items() if s != "PASS"}, "rows": rows}, sys.stdout, indent=1)


if __name__ == "__main__":
    main()
