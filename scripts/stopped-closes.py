#!/usr/bin/env python3
import argparse
import glob
import json
import os
import shutil
import subprocess
from datetime import datetime, timedelta, timezone

HOME = os.path.expanduser("~")
SESSIONS = os.environ.get("STOPPED_CLOSES_SESSIONS") or os.path.join(HOME, "Library", "Application Support", "clubmate", "plugin-data", "agents", "sessions")
STATE = os.path.join(HOME, ".clubmate", "stopped-closes", "seen.json")
KINDS = ('"session/prompt"', '"session/cancel"', '"turn_end"', '"session/close"', '"session/resume"', '"agent_message_chunk"')


def cm(*args):
    exe = shutil.which("cm") or shutil.which("clubmate") or "/usr/local/bin/cm"
    out = subprocess.run([exe, "command", "run", *args, "--json"], capture_output=True, text=True, check=True)
    return json.loads(out.stdout)


def prompt_text(payload):
    return "\n".join(b.get("text", "") for b in payload.get("prompt", []) if b.get("type") == "text")


def scan(path):
    st = {"prompt": "", "prompt_at": None, "stop": None, "end": None, "close": None, "reply": {}, "last_msg": None}
    with open(path, encoding="utf-8", errors="replace") as f:
        for line in f:
            if not any(k in line for k in KINDS):
                continue
            try:
                e = json.loads(line)
            except ValueError:
                continue
            kind, p = e.get("kind"), e.get("payload") or {}
            if kind == "session/prompt":
                st.update(prompt=prompt_text(p), prompt_at=e.get("ts"), stop=None, end=None, close=None, reply={}, last_msg=None)
            elif kind == "session/cancel":
                via = " ".join(x for x in (p.get("stoppedVia"), p.get("stoppedNode"), p.get("stoppedDevice")) if x)
                st["stop"] = {"at": e.get("ts"), "by": p.get("stoppedBy") or e.get("actor"), "byTitle": p.get("stoppedByTitle", ""), "via": via}
            elif kind == "turn_end":
                st["end"] = p.get("stopReason") or ("error" if p.get("error") else "")
            elif kind == "session/close":
                st["close"] = {"at": e.get("ts"), "actor": e.get("actor")}
            elif kind == "session/resume":
                st["close"] = None
            elif kind == "session/update" and p.get("sessionUpdate") == "agent_message_chunk":
                mid = p.get("messageId") or ""
                st["reply"][mid] = st["reply"].get(mid, "") + ((p.get("content") or {}).get("text") or "")
                st["last_msg"] = mid
    return st


def ts(text):
    return datetime.fromisoformat(text.replace("Z", "+00:00"))


def candidates(since, idle):
    out = []
    for path in glob.glob(os.path.join(SESSIONS, "agt_*.jsonl")):
        if datetime.fromtimestamp(os.path.getmtime(path), timezone.utc) < since:
            continue
        st = scan(path)
        close = st["close"]
        if not close or close["actor"] != "clubmate" or st["end"] != "cancelled" or not st["stop"]:
            continue
        if ts(close["at"]) < since or ts(close["at"]) - ts(st["stop"]["at"]) < idle:
            continue
        out.append({
            "session": os.path.basename(path)[:-len(".jsonl")],
            "stoppedAt": st["stop"]["at"],
            "stoppedBy": st["stop"]["by"] + (f" ({st['stop']['byTitle']})" if st["stop"]["byTitle"] else ""),
            "stoppedVia": st["stop"]["via"],
            "closedAt": close["at"],
            "lastPrompt": st["prompt"][:300],
            "lastReply": st["reply"].get(st["last_msg"], "").strip()[-300:],
        })
    return sorted(out, key=lambda c: c["closedAt"])


def row(session):
    rows = cm("agents.sessions", "session=" + session)
    rows = rows if isinstance(rows, list) else rows.get("sessions", [])
    return rows[0] if rows else {}


def main():
    ap = argparse.ArgumentParser(description="List agent sessions Clubmate auto-closed after their last turn was stopped.")
    ap.add_argument("--days", type=float, default=3, help="look at closes of the last N days")
    ap.add_argument("--min-idle", type=float, default=10, help="minutes between the stop and the close; a shorter gap is a close by a parent or a merge, not by the idle timer")
    ap.add_argument("--all", action="store_true", help="also list sessions reported before")
    ap.add_argument("--dry-run", action="store_true", help="do not remember the listed sessions")
    a = ap.parse_args()
    seen = set()
    if os.path.exists(STATE):
        with open(STATE) as f:
            seen = set(json.load(f))
    since = datetime.now(timezone.utc) - timedelta(days=a.days)
    found = []
    for c in candidates(since, timedelta(minutes=a.min_idle)):
        if not a.all and c["session"] in seen:
            continue
        r = row(c["session"])
        if r.get("status") != "closed" or not r.get("autoClosed"):
            continue
        c["title"] = r.get("title", "")
        found.append(c)
        print(json.dumps(c, ensure_ascii=False))
    if not a.dry_run and found:
        os.makedirs(os.path.dirname(STATE), exist_ok=True)
        with open(STATE + ".tmp", "w") as f:
            json.dump(sorted(seen | {c["session"] for c in found}), f)
        os.replace(STATE + ".tmp", STATE)
    print(f"stopped-closes: {len(found)} new")


if __name__ == "__main__":
    main()
