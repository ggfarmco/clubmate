#!/usr/bin/env python3
import argparse
import fcntl
import fnmatch
import hashlib
import html
import json
import os
import shutil
import subprocess
import sys
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
CATALOG = HERE.parent.parent / "design" / "registry" / "catalog.json"
FRESH, STALE, WRONG, MISSING = "fresh", "stale", "wrong", "missing"
EXIT_STALE = 4


def fail(text):
    sys.exit(f"registry: {text}")


def git(*args):
    return subprocess.run(["git", *args], capture_output=True, text=True)


def main_checkout():
    out = git("rev-parse", "--path-format=absolute", "--git-common-dir")
    if out.returncode:
        fail(f"{os.getcwd()} is not in a git repo")
    return Path(out.stdout.strip()).parent


def main_head(root):
    out = git("-C", str(root), "rev-parse", "--verify", "-q", "HEAD^{commit}")
    if out.returncode:
        fail(f"{root} has no commit")
    return out.stdout.strip()


class Catalog:
    def __init__(self):
        data = json.loads(CATALOG.read_text())
        self.shots = {s["id"]: s for s in data["shots"]}
        self.paths = data["paths"]
        groups = {
            "ALL": list(self.shots),
            "MAC": [i for i, s in self.shots.items() if s["device"] == "mac"],
            "PHONE": [i for i, s in self.shots.items() if s["device"] != "mac"],
        }
        for rule in self.paths:
            ids = []
            for name in rule["shots"]:
                if name not in groups and name not in self.shots:
                    fail(f"{CATALOG}: {rule['files'][0]} names the unknown shot {name}")
                ids += groups.get(name, [name])
            rule["ids"] = ids

    def of(self, path):
        for rule in self.paths:
            if any(fnmatch.fnmatchcase(path, glob) for glob in rule["files"]):
                return rule["ids"]
        return []

    def of_all(self, paths):
        hit = {i for p in paths for i in self.of(p)}
        return [i for i in self.shots if i in hit]


class Registry:
    def __init__(self):
        self.root = main_checkout()
        self.dir = self.root / "build" / "design-registry"
        self.file = self.dir / "index.json"
        self.catalog = Catalog()
        self.head = main_head(self.root)
        self.changed = {}

    def index(self):
        try:
            return json.loads(self.file.read_text())
        except FileNotFoundError:
            return {}

    def files_since(self, sha):
        if sha not in self.changed:
            out = git("-C", str(self.root), "diff", "--name-only", "--no-renames", sha, self.head)
            self.changed[sha] = out.stdout.splitlines() if out.returncode == 0 else None
        return self.changed[sha]

    def state(self, shot, entry):
        if not entry or not (self.dir / entry["file"]).is_file():
            return MISSING, "never captured"
        why = shot.get("wrong") or entry.get("wrong")
        if why:
            return WRONG, why
        files = self.files_since(entry["sha"])
        if files is None:
            return STALE, f"its commit {entry['sha'][:9]} is gone"
        hits = [f for f in files if shot["id"] in self.catalog.of(f)]
        if not hits:
            return FRESH, ""
        return STALE, f"{len(hits)} files changed since {entry['sha'][:9]}: " + ", ".join(hits[:5]) + (", …" if len(hits) > 5 else "")

    def rows(self):
        index = self.index()
        for shot in self.catalog.shots.values():
            entry = index.get(shot["id"])
            state, why = self.state(shot, entry)
            yield shot, entry, state, why

    def lock(self):
        self.dir.mkdir(parents=True, exist_ok=True)
        handle = open(self.dir / ".lock", "w")
        fcntl.flock(handle, fcntl.LOCK_EX)
        return handle

    def write(self, name, text):
        tmp = self.dir / f".{name}.tmp"
        tmp.write_text(text)
        tmp.replace(self.dir / name)


def publish(reg, run):
    manifest = json.loads((run / "manifest.json").read_text())
    sha = manifest["head"]
    if git("-C", str(reg.root), "merge-base", "--is-ancestor", sha, reg.head).returncode:
        fail(f"{sha[:9]} is not in the main checkout's branch: only shots of landed code go into the registry")
    with reg.lock():
        index = reg.index()
        seen = {}
        done = []
        for name in reg.catalog.shots:
            if name not in manifest["shots"]:
                continue
            src = run / "shots" / f"{name}.png"
            if not src.is_file():
                src = run / f"{name}.png"
            old = index.get(name)
            if not src.is_file() or (old and old["at"] > manifest["capturedAt"]):
                continue
            tmp = reg.dir / f".{name}.tmp"
            shutil.copyfile(src, tmp)
            tmp.replace(reg.dir / f"{name}.png")
            entry = {"file": f"{name}.png", "sha": sha, "at": manifest["capturedAt"]}
            digest = hashlib.sha256(src.read_bytes()).hexdigest()
            if digest in seen:
                entry["wrong"] = f"the same picture as {seen[digest]}"
            seen.setdefault(digest, name)
            index[name] = entry
            done.append(name)
        index = {k: v for k, v in index.items() if k in reg.catalog.shots}
        reg.write("index.json", json.dumps(index, indent=1, sort_keys=True) + "\n")
        page(reg)
    print(f"published {len(done)} shots of {sha[:9]} to {reg.dir}")


def refresh(reg, ids):
    if not ids:
        ids = [s["id"] for s, _, state, _ in reg.rows() if state != FRESH]
    unknown = [i for i in ids if i not in reg.catalog.shots]
    if unknown:
        fail(f"unknown shot {unknown[0]} (see list)")
    if not ids:
        print("every shot is fresh")
        return
    key = f"registry-{int(time.time())}"
    run = reg.root / ".worktrees" / "design-check" / key
    run.mkdir(parents=True)
    (run / "boards").write_text("\n".join(ids) + "\n")
    env = {k: v for k, v in os.environ.items() if not k.startswith(("CLUBMATE_", "DESIGN_CHECK_"))}
    env["DESIGN_CHECK_RUN"] = key
    try:
        code = subprocess.run(["nice", str(HERE / "capture.sh")], cwd=reg.root, env=env).returncode
        if code:
            shutil.copytree(run / "logs", reg.dir / "last-failure", dirs_exist_ok=True)
            fail(f"capture ended with {code}; logs in {reg.dir / 'last-failure'}")
    finally:
        git("-C", str(reg.root), "worktree", "remove", "--force", str(run / "tree"))
        shutil.rmtree(run, ignore_errors=True)


PAGE = """<!doctype html><html lang="en"><meta charset="utf-8"><title>Design registry</title>
<style>
:root{color-scheme:light dark;--ink:light-dark(#1d211b,#e6eadf);--muted:light-dark(#5f6758,#9aa390);--ground:light-dark(#f7f7f2,#141813);--line:light-dark(#d9dcd0,#2c332a);--warn:light-dark(#8a5a00,#f2b84b)}
body{margin:0;padding:24px;background:var(--ground);color:var(--ink);font:14px/1.5 -apple-system,sans-serif}
input{font:inherit;width:min(420px,100%);box-sizing:border-box;padding:8px 10px;border:1px solid var(--line);border-radius:6px;background:transparent;color:inherit}
h2{font-size:16px;margin:32px 0 12px}.grid{display:grid;gap:20px;grid-template-columns:repeat(auto-fill,minmax(280px,1fr))}
figure{margin:0}img{width:100%;height:220px;object-fit:contain;object-position:left top;display:block}
figcaption{margin-top:8px}.id{font-weight:600;overflow-wrap:anywhere}.muted{color:var(--muted)}.warn{color:var(--warn)}
</style><h1>Design registry</h1><p class="muted">__NOTE__</p><input type="search" placeholder="Screen, state, device or id" aria-label="Search">
__BODY__
<script>
document.querySelector("input").addEventListener("input",e=>{const q=e.target.value.toLowerCase().split(/\\s+/).filter(Boolean);
document.querySelectorAll("figure").forEach(f=>{f.hidden=!q.every(w=>f.dataset.text.includes(w))});
document.querySelectorAll("section").forEach(s=>{s.hidden=!s.querySelector("figure:not([hidden])")})});
</script></html>
"""


def page(reg):
    groups = {}
    for shot, entry, state, why in reg.rows():
        text = " ".join(str(shot[k]) for k in ("id", "device", "look", "size", "screen", "state")) + " " + state
        note = f'<div class="warn">{state}: {html.escape(why)}</div>' if state != FRESH else ""
        picture = f'<a href="{entry["file"]}"><img loading="lazy" src="{entry["file"]}?{entry["sha"][:9]}" alt="{html.escape(shot["state"])}"></a>' if state != MISSING else ""
        at = f' · {entry["at"][:10]} · {entry["sha"][:9]}' if entry else ""
        groups.setdefault(shot["screen"], []).append(
            f'<figure data-text="{html.escape(text.lower())}">{picture}<figcaption><div class="id">{shot["id"]}</div>'
            f'<div>{html.escape(shot["state"])}</div><div class="muted">{shot["device"]} · {shot["look"]} · {shot["size"]}{at}</div>{note}</figcaption></figure>')
    body = "\n".join(f"<section><h2>{html.escape(k)}</h2><div class=\"grid\">{''.join(v)}</div></section>" for k, v in sorted(groups.items()))
    note = f"Checked against {reg.head[:9]}. Run scripts/design/registry.py page to check again."
    reg.write("index.html", PAGE.replace("__NOTE__", note).replace("__BODY__", body))


def show(reg, query):
    words = [w.lower() for w in query]
    for shot, entry, state, why in reg.rows():
        line = "\t".join([shot["id"], state, f'{shot["device"]} {shot["look"]} {shot["size"]}', f'{shot["screen"]}: {shot["state"]}'])
        if all(w in line.lower() for w in words):
            print(line + (f"\t({why})" if why else ""))


def get(reg, name):
    for shot, entry, state, why in reg.rows():
        if shot["id"] != name:
            continue
        if state in (WRONG, MISSING):
            fail(f"{name} is {state}: {why}")
        print(reg.dir / entry["file"])
        if state == STALE:
            print(f"registry: {name} is stale: {why}", file=sys.stderr)
            sys.exit(EXIT_STALE)
        return
    fail(f"unknown shot {name} (see list)")


def main():
    parser = argparse.ArgumentParser(description="The ready screenshots of the app: build/design-registry in the main checkout.")
    verbs = parser.add_subparsers(dest="verb", required=True)
    verbs.add_parser("list", help="id, state, device and what each shot shows").add_argument("query", nargs="*")
    verbs.add_parser("get", help="print the path of a shot; exit 4 with the changed files when it is stale").add_argument("id")
    verbs.add_parser("refresh", help="capture shots of the main checkout's HEAD again (default: each one that is not fresh)").add_argument("ids", nargs="*")
    verbs.add_parser("publish", help="take the shots of a capture run").add_argument("run", type=Path)
    verbs.add_parser("page", help="write index.html again and print its path")
    verbs.add_parser("boards", help="the shots that the files on stdin change").add_argument("--explain", action="store_true")
    args = parser.parse_args()
    if args.verb == "boards":
        catalog = Catalog()
        files = sys.stdin.read().splitlines()
        if args.explain:
            for f in files:
                if ids := catalog.of(f):
                    print(f"changed: {f} -> {' '.join(ids)}", file=sys.stderr)
        print("\n".join(catalog.of_all(files)))
        return
    reg = Registry()
    if args.verb == "list":
        show(reg, args.query)
    elif args.verb == "get":
        get(reg, args.id)
    elif args.verb == "refresh":
        refresh(reg, args.ids)
    elif args.verb == "publish":
        publish(reg, args.run.resolve())
    else:
        with reg.lock():
            page(reg)
        print(reg.dir / "index.html")


main()
