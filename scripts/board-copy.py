#!/usr/bin/env python3
"""Copy one Factory board into the fresh state folder of a test app.

usage: board-copy.py [--board ID] [--from-ws ID] [--to-ws ID] [--repo DIR] FROM_STATE TO_STATE

FROM_STATE is read only. Only the Factory keys of that board are written to
TO_STATE/plugins.db; the board is off and its agents have a name and roles only.
"""

import argparse
import json
import os
import sqlite3
import sys

PLUGIN = "factory"
KV = """CREATE TABLE IF NOT EXISTS kv(
	plugin TEXT NOT NULL,
	key TEXT NOT NULL,
	value TEXT NOT NULL,
	PRIMARY KEY(plugin, key)
)"""
CARD_DROP = ("branch", "backlog", "where", "from", "outsideWakes", "settled")
REQUEST_DROP = ("run", "execRequest", "deciderRun", "started", "startFails")
AGENT_KEEP = ("id", "name", "roles")


def rows(db, prefix):
    end = prefix[:-1] + chr(ord(prefix[-1]) + 1)
    query = "SELECT key, value FROM kv WHERE plugin = ? AND key >= ? AND key < ? ORDER BY key"
    return [(key, json.loads(value)) for key, value in db.execute(query, (PLUGIN, prefix, end))]


def pick_board(db, board, ws):
    found = [(key.split("/")[1], value) for key, value in rows(db, "board/")]
    found = [(w, b) for w, b in found if (not board or b["id"] == board) and (not ws or w == ws)]
    if len(found) != 1:
        names = "\n".join(f"  --from-ws {w} --board {b['id']}  {b['title']}" for w, b in found)
        sys.exit(f"{len(found)} boards fit, name one:\n{names}")
    return found[0]


def copied(db, board, src, dst, repo):
    board_id = board["id"]
    board = {k: v for k, v in board.items() if k not in ("pending", "source")}
    board.update(live=False, repo=repo, base="main" if repo else "", automation={"on": False, "perDay": 0})
    yield f"board/{dst}/{board_id}", board
    cards = {c["id"]: c for _, c in rows(db, f"card/{src}/") if c["board"] == board_id}
    for card_id, card in cards.items():
        yield f"card/{dst}/{card_id}", {k: v for k, v in card.items() if k not in CARD_DROP}
        for key, chunk in rows(db, f"tl/{src}/{card_id}/"):
            entries = [{k: v for k, v in e.items() if k != "run"} for e in chunk]
            yield f"tl/{dst}/{card_id}/{key.rsplit('/', 1)[1]}", entries
    for key, request in rows(db, f"req/{src}/"):
        if request["card"] in cards:
            yield f"req/{dst}/{request['id']}", {k: v for k, v in request.items() if k not in REQUEST_DROP}
    for key, refs in rows(db, f"tlb/{src}/{board_id}/"):
        yield f"tlb/{dst}/{board_id}/{key.rsplit('/', 1)[1]}", refs
    for _, agent in rows(db, f"agent/{src}/"):
        yield f"agent/{dst}/{agent['id']}", {k: agent[k] for k in AGENT_KEEP if k in agent} | {"runtime": "claude", "cardsAtOnce": 1}
    yield f"seq/{dst}", max((c["number"] for c in cards.values()), default=0)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("from_state")
    parser.add_argument("to_state")
    parser.add_argument("--board", default="")
    parser.add_argument("--from-ws", default="")
    parser.add_argument("--to-ws", default="")
    parser.add_argument("--repo", default="", help="a scratch repo for the copied board")
    args = parser.parse_args()
    source, target = (os.path.realpath(os.path.join(d, "plugins.db")) for d in (args.from_state, args.to_state))
    if source == target:
        sys.exit("both folders are the same")
    with sqlite3.connect(f"file:{source}?mode=ro", uri=True) as db:
        ws, board = pick_board(db, args.board, args.from_ws)
        out = list(copied(db, board, ws, args.to_ws or ws, args.repo))
    os.makedirs(os.path.dirname(target), mode=0o700, exist_ok=True)
    with sqlite3.connect(target) as db:
        db.execute(KV)
        if rows(db, "board/"):
            sys.exit(f"{target} has a board already: give a fresh state folder")
        db.executemany("INSERT INTO kv(plugin, key, value) VALUES(?, ?, ?)", [(PLUGIN, k, json.dumps(v, ensure_ascii=False)) for k, v in out])
    kinds = {}
    for key, _ in out:
        kinds[key.split("/")[0]] = kinds.get(key.split("/")[0], 0) + 1
    print(f"{board['title']}: " + ", ".join(f"{n} {kind}" for kind, n in sorted(kinds.items())))


if __name__ == "__main__":
    main()
