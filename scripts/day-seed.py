#!/usr/bin/env python3
"""Write invented daily retros of the Factory into the state folder of a test app.

usage: day-seed.py [--top STATE] [--repo DIR] STATE_DIR WORKSPACE_ID

Writes one board with ten agents, twelve finished cards and one day for each
state; --top names the state of the newest day. Restart the plugin after it:
  scripts/test-app.sh cm <name> -- plugin restart factory
Every name and text here is invented.
"""

import argparse
import hashlib
import json
import os
import sqlite3
import sys
from datetime import datetime, timedelta, timezone

PLUGIN = "factory"
KV = """CREATE TABLE IF NOT EXISTS kv(
	plugin TEXT NOT NULL,
	key TEXT NOT NULL,
	value TEXT NOT NULL,
	PRIMARY KEY(plugin, key)
)"""
AGENTS = [
    ("ana", "Ana", "analyst"), ("archie", "Archie", "architect"), ("dev1", "Dev-1", "dev"), ("dev2", "Dev-2", "dev"),
    ("dev4", "Dev-4", "dev"), ("kim", "Kim", "keeper"), ("quinn", "Quinn", "qa"), ("rae", "Rae", "review"),
    ("sam", "Sam", "security"), ("wren", "Wren", "writer"),
]
ROLES = {"analyst": "Analyst", "architect": "Architect", "dev": "Developer", "keeper": "Structure", "qa": "QA", "review": "Code review", "security": "Security", "writer": "Writer"}
CARDS = [
    "Gift cards at the checkout", "Search shows sold-out items", "Remember the delivery address", "Retry a failed card payment",
    "Order history on the phone", "Limit the login attempts", "Faster product pages", "Fix the VAT line on the invoice",
    "Show the stock of each shop", "Refund a part of an order", "A size guide for shoes", "Sort the reviews by date",
]
THINGS = ["the cart", "the price list", "the invoice template", "the stock counter", "the login form", "the search index", "the order export", "the mail queue"]
RULES = [
    "Before you end the step, run the tests that read {}: a red one costs a whole round.",
    "Keep one place that decides about {}. The page and the mail read it, they do not count again.",
    "Look at {} with an empty list, with one row and with two hundred rows before you hand the card over.",
    "A change to {} needs a word in the release notes, since the shops print them.",
    "Do not cache {} for longer than a minute: the shops change it by hand during the day.",
]
STATES = ("full", "undone", "running", "limit", "alone", "list", "write", "tidy", "noproblem", "quiet", "onlytidy", "failed", "idle", "off", "usernotes", "old", "first")
OPEN = {"running", "limit", "alone", "list", "write", "tidy"}
HISTORY = ("full", "quiet", "noproblem", "onlytidy", "usernotes", "failed", "idle", "old", "first")


def iso(at):
    return at.astimezone(timezone.utc).isoformat().replace("+00:00", "Z")


def lesson_text(n):
    return RULES[n % len(RULES)].format(THINGS[(n // len(RULES)) % len(THINGS)]) + (f" It came up on card #{n % 12 + 1}." if n % 3 else "")


def note(note_id, text, at, source, **more):
    return {"id": note_id, "text": text, "at": iso(at), "source": source} | more


def size(before, after):
    def seen(notes):
        total, n = 0, 0
        for x in sorted(notes, key=lambda x: x["at"], reverse=True):
            total += len(x["text"])
            if total > 12000:
                break
            n += 1
        return n
    return {"before": sum(len(x["text"]) for x in before), "after": sum(len(x["text"]) for x in after), "had": len(before), "saw": seen(before), "has": len(after), "sees": seen(after)}


class Seed:
    def __init__(self, ws, repo, top):
        self.ws, self.repo, self.top = ws, repo, top
        self.now = datetime.now().astimezone()
        self.rows = {}
        self.notes = {a: [] for a, _, _ in AGENTS}

    def put(self, key, value):
        self.rows[key] = value

    def board(self):
        steps = [{"id": r, "title": t, "role": r, "column": "work"} for r, t in ROLES.items()]
        done = {"id": "done", "title": "Done", "column": "done"}
        self.put(f"board/{self.ws}/fb_shop", {
            "id": "fb_shop", "title": "Web shop", "template": "development", "repo": self.repo, "base": "main" if self.repo else "",
            "columns": [{"id": "work", "title": "In work", "kind": "progress"}, {"id": "done", "title": "Done", "kind": "done"}], "steps": [*steps, done],
            "moves": [{"from": a["id"], "to": b["id"]} for a, b in zip(steps, steps[1:])] + [{"from": steps[-1]["id"], "to": "done"}, {"from": "keeper", "to": "dev", "back": True}],
            "roles": [{"id": r, "title": t} for r, t in ROLES.items()], "live": True, "version": 1, "automation": {"on": False, "perDay": 0}, "outsideWakeCap": 3, "edit": 1,
        })
        for i, title in enumerate(CARDS):
            at, card = self.now - timedelta(hours=14 + i), f"fc_{i + 1:02d}"
            self.put(f"card/{self.ws}/{card}", {"id": card, "number": i + 1, "board": "fb_shop", "title": title, "step": "done", "state": "done", "requester": "user:local", "broughtBy": "user:local", "marks": {}, "since": iso(at), "updated": iso(at), "boardVersion": 1, "log": [{"state": "done", "at": iso(at)}]})
            self.put(f"tl/{self.ws}/{card}/0", [
                {"id": f"te_{card}_1", "at": iso(at - timedelta(hours=3)), "by": "agent:dev1", "kind": "move", "from": "dev", "to": "keeper"},
                {"id": f"te_{card}_2", "at": iso(at - timedelta(hours=2)), "by": "agent:kim", "kind": "move", "from": "keeper", "to": "dev", "back": True, "why": "The rule stands in two places."},
            ])
        self.put(f"seq/{self.ws}", len(CARDS))
        self.put(f"dayfrom/{self.ws}", iso(self.now))
        self.put(f"daychecked/{self.ws}", self.now.strftime("%Y-%m-%d"))

    def signal(self, card):
        return "s" + hashlib.sha256("\0".join((card, "back", f"te_{card}_2")).encode()).digest()[:4].hex()

    def spend(self, day, times, end):
        stages = sorted(times.items(), key=lambda x: x[1])
        pieces = [{"from": iso(at + timedelta(seconds=30)), "at": iso(at + timedelta(seconds=60)), "usd": {"alone": 11.4, "list": 0.6, "talk": 12.3, "write": 0.1, "tidy": 5.6}[stage]} for stage, at in stages if stage != "done"]
        self.put(f"spend/{self.ws}/{day}", {"card": day, "sessions": [{"session": f"as_{day}", "card": day, "agent": "claude", "reports": True, "createdAt": iso(end), "closed": True, "rev": 1, "gone": True, "pieces": pieces}]})

    def day(self, state, at, last):
        day = f"fd_{at:%m%d}"
        date, out = at.strftime("%Y-%m-%d"), {"id": f"fd_{at:%m%d}", "date": at.strftime("%Y-%m-%d"), "at": iso(at)}
        cards = [] if state in ("onlytidy", "first", "idle") else [f"fc_{n:02d}" for n in range(1, 13)]
        offsets = {"alone": 0, "list": 6, "talk": 8, "write": 27, "tidy": 28, "done": 46} if cards else {"tidy": 0, "done": 21}
        stage = {"running": "talk", "limit": "talk"}.get(state, state if state in OPEN else "done")
        if stage == "done" and state == "off":
            offsets = {"alone": 0, "list": 6, "talk": 8, "write": 27, "done": 28}
        times = {}
        for name, minutes in offsets.items():
            times[name] = at + timedelta(minutes=minutes)
            if name == stage:
                break
        if state in OPEN:
            shift = self.now - timedelta(minutes=7) - times[stage]
            times = {k: v + shift for k, v in times.items()}
            out["at"] = iso(at + shift)
        out |= {"cards": cards, "stage": stage, "times": {k: iso(v) for k, v in times.items()}}
        if cards:
            self.talk(state, day, stage, out, times)
        if stage == "done" and state != "off":
            self.tidy(state, day, date, out, at, last)
        if state == "old":
            out["dropped"] = True
        if state != "old":
            self.spend(day, times, times.get("done", self.now))
        self.put(f"day/{self.ws}/{day}", out)

    def talk(self, state, day, stage, out, times):
        far = self.now + timedelta(days=3)
        seats = []
        for agent, name, role in AGENTS:
            seat = {"role": agent, "title": name, "roles": [role], "card": day, "step": "talk", "agent": f"agent:{agent}", "run": f"run_{day}_{agent}", "at": out["at"], "tries": 1, "state": "in", "spoke": True}
            if agent == "wren":
                seat |= {"state": "missing", "spoke": False, "why": "at its usage limit for too long", "limitBack": iso(far)}
            if stage in ("alone", "talk") and agent in ("dev4", "quinn", "rae", "sam") and state != "limit":
                seat["state"] = "working"
            if state == "limit" and agent != "wren":
                seat |= {"state": "working", "limited": True, "limitBack": iso(self.now + timedelta(hours=2)), "runtime": "claude"}
            if stage == "alone" and seat["state"] == "working":
                seat["spoke"] = False
            seats.append(seat)
        council = {"id": day, "seats": seats, "opened": out["at"], "talk": {"phase": "alone", "round": 0, "rounds": 3}}
        out["council"] = council
        if stage == "list":
            out["runs"] = {"list": {"role": "list", "title": "", "card": day, "step": "list", "agent": "agent:ana", "run": f"run_{day}_list", "at": out["at"], "tries": 1, "state": "working"}}
        said = {a: {"none": "Both designs of the day passed after one round, and nothing came back later.", "at": out["at"]} for a, _, _ in AGENTS if a != "wren"}
        if state != "noproblem":
            s = [self.signal(f"fc_{n:02d}") for n in range(1, 13)]
            two = lambda text: {"text": text, "acts": [{"role": "dev", "text": text}, {"role": "review", "text": text}]}
            said["dev1"] = {"at": out["at"], "points": [
                {"id": "p1", "title": "One rule stands in two places", "text": "#1 came back because of two copies. I made one of them myself an hour before the end of the step.", "refs": [s[0]]},
                {"id": "p2", "title": "Cards were handed over without a fresh main", "text": "On #2 the review stopped on conflicts.", "refs": ["2"], "proposal": {"text": "The developer merges main before the end of the step.", "acts": [{"role": "dev", "text": "Merge main."}]}}]}
            said["kim"] = {"at": out["at"], "points": [{"id": "p3", "title": "The same rule twice", "text": "Four cards of the day came back for one cause: a rule was written twice inside the card.", "refs": ["1", "2", "3", "5"], "proposal": two("Let the developer search the whole project for copies.")}]}
            said["quinn"] = {"at": out["at"], "points": [{"id": "p4", "title": "Is a full check needed after a small fix", "text": "After a fix of three lines #3 waited for the full check again.", "refs": ["3"], "proposal": {"text": "Repeat the whole check after each fix.", "acts": [{"role": "qa", "text": "Repeat all."}]}}]}
            said["ana"] = {"at": out["at"], "points": [{"id": f"p{5 + i}", "title": t, "text": f"{t}: it cost one round.", "refs": [str(6 + i)]} for i, t in enumerate(("The board changed in the middle of a step", "A picture was made for the old text", "Two cards waited for one answer"))]}
        if stage in ("alone",):
            said = {a: v for a, v in said.items() if a not in ("dev4", "quinn", "rae", "sam")}
        for a, v in said.items():
            self.put(f"talk/{self.ws}/{day}/0/{a}", v)
        if stage in ("alone", "list") or state == "noproblem":
            return
        topics = [
            {"id": "t1", "title": "One rule stands in two places of one card", "cause": "The author reads the new code, not the whole change, so the second copy stays.", "cards": ["fc_01", "fc_02", "fc_03", "fc_05"], "points": ["p1", "p3"]},
            {"id": "t2", "title": "Cards were handed over without a fresh main", "cause": "Nobody merges main before the end of the step.", "cards": ["fc_02", "fc_04"], "points": ["p2"]},
            {"id": "t3", "title": "Is a full check needed after a small fix", "cards": ["fc_03"], "points": ["p4"]},
            {"id": "t4", "title": "The board changed in the middle of a step", "cards": ["fc_06"], "points": ["p5"], "listed": True},
            {"id": "t5", "title": "A picture was made for the old text", "cards": ["fc_07"], "points": ["p6"], "listed": True},
        ]
        out["topics"] = topics
        rule = "Read your whole change for copies before you hand the card over. The structure check names both places and the short form."
        merge = "Merge main into the branch before the end of the step, then run the tests again."
        first = {"n": 1, "seat": "kim", "round": 0, "text": "Let the developer search the whole project for copies.", "acts": [{"role": "dev", "text": "Search the project."}]}
        second = {"n": 2, "seat": "kim", "round": 2, "text": rule, "acts": [{"role": "dev", "text": rule}, {"role": "keeper", "text": rule}]}
        over = stage not in ("talk",)
        council["talk"] |= {"phase": "done" if over else "together", "round": 3 if over else 2, "topics": [
            {"id": "t1", "title": topics[0]["title"], "points": ["p1", "p3"], "state": "agreed" if over else "open", "proposals": [first, second], "agreed": ["dev1", "dev2", "kim", "rae"], "chosen": 2},
            {"id": "t2", "title": topics[1]["title"], "points": ["p2"], "state": "agreed" if over else "open", "proposals": [{"n": 1, "seat": "dev1", "round": 0, "text": merge, "acts": [{"role": "dev", "text": merge}, {"role": "backlog", "text": "Show on the card that its branch is behind main."}]}], "agreed": ["dev1", "dev2", "quinn"], "chosen": 1},
            {"id": "t3", "title": topics[2]["title"], "points": ["p4"], "state": "split" if over else "open", "proposals": [{"n": 1, "seat": "quinn", "round": 0, "text": "Repeat the whole check after each fix.", "acts": []}, {"n": 2, "seat": "dev1", "round": 1, "text": "Check only what the fix touched.", "acts": []}], "chosen": 1, "agreed": ["quinn"], "second": 2, "secondBy": ["dev1"]},
        ]}
        say = lambda topic, stand, n=0, text="", fact="", to="": {k: v for k, v in {"topic": topic, "stand": stand, "proposal": n, "text": text, "fact": fact, "to": to}.items() if v}
        rounds = {
            1: {"dev2": [say("t1", "object", 1, "Nobody can read the whole project: it takes longer than the return. All copies on #3 were inside my own change.", s[2])], "dev1": [say("t1", "agree", 1, "Such a search finds both copies on #1.", s[0]), say("t3", "propose", 2, "No. The last return was about three small things. Check what the fix touched.", "3")], "sam": [say("t1", "pass")]},
            2: {"kim": [say("t1", "propose", 2, "Dev-2 is right: only the own change. And I name both places and the short form, so the fix takes one round.", s[1])], "rae": [say("t1", "pass", 0, "I read #2 before Kim and missed seven copies, so a second reading does not catch them.", "2", "dev2")], "dev2": [say("t2", "agree", 1, "The conflicts on #2 were mine too.", "2")]},
            3: {"dev1": [say("t1", "agree", 2, "On #1 both copies were in the change.", s[0])], "dev2": [say("t1", "agree", 2, "This is what I proposed.", "p3")], "rae": [say("t1", "agree", 2, "", "2")], "quinn": [say("t2", "agree", 1, "I would not wait for the second build.", "4"), say("t3", "agree", 1, "A fix of three lines broke the invoice last week.", "8")]},
        }
        for r, seats_said in rounds.items():
            if r <= council["talk"]["round"]:
                for i, (a, says) in enumerate(seats_said.items()):
                    self.put(f"talk/{self.ws}/{day}/{r}/{a}", {"says": says, "at": iso(times["talk"] + timedelta(minutes=r, seconds=i))})
        if stage != "done" and stage != "tidy":
            return
        date = datetime.strptime(out["date"], "%Y-%m-%d")
        source = f"retro {date.day} {date:%b}"
        out["lessons"] = []
        for key, topic, role, text, agents in (("l1", "t1", "dev", rule, ["dev1", "dev2", "dev4"]), ("l2", "t1", "keeper", rule, ["kim"]), ("l3", "t2", "dev", merge, ["dev1", "dev2"])):
            ids = {a: f"fn_{day}_{key}_{a}" for a in agents}
            out["lessons"].append({"key": f"{day}{key}", "topic": topic, "role": role, "text": text, "notes": ids} | ({"left": ["dev4"]} if key == "l3" else {}))
            if state == self.top:
                for a, n in ids.items():
                    self.notes[a].append(note(n, text, self.now, source, new=True, run=f"run_{day}_{a}"))
        out["ideas"] = [{"topic": "t2", "text": "Show on the card that its branch is behind main.", "task": 214}]

    def tidy(self, state, day, date, out, at, last):
        tidy = {"state": "applied", "parts": 1, "sizes": {}}
        out["tidy"] = tidy
        if state in ("failed", "idle"):
            tidy |= {"state": "failed" if state == "failed" else "skipped", "tries": 2}
            return
        quiet, plan = state == "quiet", []
        before, after, images = ({a: [] for a, _, _ in AGENTS} for _ in range(3))
        for i, (agent, name, role) in enumerate(AGENTS):
            count = 6 + i if quiet else (150 if agent.startswith("dev") else 130 if i % 2 else 24)
            before[agent] = [note(f"fn_{day}_{agent}_{n}", lesson_text(n + 3 * i), at - timedelta(days=30, minutes=n), "retro #7") for n in range(count)]
        shared = [note(f"fn_{day}_new_{n}", lesson_text(n) + " " + lesson_text(n + 7), at + timedelta(minutes=30), f"cleanup {at.day} {at:%b}") for n in range(12)]
        for i, (agent, name, role) in enumerate(AGENTS):
            for n, x in enumerate(before[agent]):
                item = {"note": x["id"], "do": "remove", "why": "Needed once, on card #7"}
                kind = 0 if n % 13 == 12 else n % 9
                if quiet and n > 1 or n % 13 == 12 and agent not in ("dev2", "dev4") or (count := len(before[agent])) < 30 and n > 8:
                    after[agent].append(x)
                    continue
                if kind == 1:
                    item |= {"why": "The project rules say it", "proof": "docs/rules.md"}
                elif kind in (2, 3, 4, 5):
                    item |= {"do": "merge", "into": shared[n % 12]["id"], "why": "Says the same as a lesson of Dev-1"}
                elif kind == 6:
                    item |= {"do": "move", "to": "qa", "text": x["text"], "why": "QA asks for these checks"}
                elif kind == 7:
                    item |= {"do": "idea", "text": "A test can read this.", "why": "A test can catch this, so nobody has to remember it"}
                elif kind == 8:
                    item |= {"do": "change", "text": x["text"] + " Say it in one sentence.", "why": "Shorter"}
                plan.append(item)
                now = x | {"text": item["text"]} if kind == 8 else None
                images[agent].append({"note": x["id"], "row": x["id"], "before": x} | ({"after": now} if now else {}))
                if now:
                    after[agent].append(now)
            if role == "dev" and not quiet:
                for x in shared:
                    if agent == "dev1":
                        images[agent].append({"note": x["id"], "row": x["id"], "before": x | {"source": "own note"}})
                        plan.append({"note": x["id"], "do": "lesson", "to": "dev", "text": x["text"], "why": "Each developer needs it"})
                    copy = x | {"id": f"{x['id']}_{agent}"}
                    after[agent].append(copy)
                    images[agent].append({"note": copy["id"], "row": x["id"], "after": copy})
                for x in before["dev1"][12::13] if agent != "dev1" else []:
                    copy = x | {"id": f"{x['id']}_{agent}"}
                    after[agent].append(copy)
                    images[agent].append({"note": copy["id"], "row": x["id"], "after": copy})
            tidy["sizes"][agent] = size(before[agent], after[agent])
        tidy["items"] = len(plan)
        if state in ("full", "first"):
            tidy["own"] = 37
        if state == "usernotes":
            tidy["left"] = ["sam"]
        if state == "undone":
            tidy |= {"undone": iso(self.now - timedelta(minutes=40) if state == self.top else at + timedelta(hours=8)), "kept": [f"fn_{day}_dev1_{n}" for n in (12, 25)] + [f"fn_{day}_kim_12"]}
        if state == self.top:
            for agent, _, _ in AGENTS:
                self.notes[agent] += before[agent] if state == "undone" else after[agent]
            if state == "full":
                back = before["dev2"][2]
                tidy["back"] = {back["id"]: iso(self.now - timedelta(minutes=25))}
                self.notes["dev2"].append(back)
        if state != "old":
            self.put(f"daytidy/{self.ws}/{day}/0", plan)
            for agent in images:
                self.put(f"dayundo/{self.ws}/{day}/{agent}", images[agent])

    def write(self):
        self.board()
        night = self.now.replace(hour=2, minute=0, second=0, microsecond=0)
        if night > self.now:
            night -= timedelta(days=1)
        order = [self.top] + (["undone"] if self.top == "off" else []) + [s for s in HISTORY if s != self.top]
        for i, state in enumerate(order):
            days = i if state not in ("old", "first") else 70 + i
            self.day(state, night - timedelta(days=days), i == len(order) - 1)
        for agent, name, role in AGENTS:
            fresh = self.notes[agent]
            notes = fresh if any("new" not in n for n in fresh) else fresh + [note(f"fn_{agent}_{n}", lesson_text(n), self.now - timedelta(days=9, minutes=n), "retro #7") for n in range(150 if role == "dev" else 9)]
            notes = [note(f"fn_{agent}_old", "Ask before you change the public price.", self.now - timedelta(days=4), "retro #7", new=True, run="run_old")] + notes
            self.put(f"agent/{self.ws}/{agent}", {"id": agent, "name": name, "roles": [ROLES[role]], "runtime": "claude", "cardsAtOnce": 1, "memory": notes})
        return self.rows


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("state_dir")
    parser.add_argument("workspace")
    parser.add_argument("--top", default="full", choices=[s for s in STATES if s not in ("old", "first")])
    parser.add_argument("--repo", default="", help="a scratch repo for the board")
    args = parser.parse_args()
    target = os.path.realpath(args.state_dir)
    if "clubmate-test-" not in target:
        sys.exit("day-seed.py writes only to the state folder of a test app")
    rows = Seed(args.workspace, args.repo, args.top).write()
    with sqlite3.connect(os.path.join(target, "plugins.db")) as db:
        db.execute(KV)
        for prefix in ("board", "card", "agent", "day", "daytidy", "dayundo", "talk", "tl", "spend"):
            db.execute("DELETE FROM kv WHERE plugin = ? AND key LIKE ?", (PLUGIN, f"{prefix}/{args.workspace}/%"))
        db.executemany("INSERT OR REPLACE INTO kv(plugin, key, value) VALUES(?, ?, ?)", [(PLUGIN, k, json.dumps(v)) for k, v in rows.items()])
    print(f"{args.top} on top: {sum(k.startswith('day/') for k in rows)} days, {len(rows)} rows")


if __name__ == "__main__":
    main()
