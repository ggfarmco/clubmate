# /// script
# requires-python = "==3.12.*"
# dependencies = ["numpy==2.5.5"]
# [tool.uv]
# exclude-newer = "2026-12-15T00:00:00Z"
# ///
import argparse
import base64
import json
import os
import shutil
import sys

import engines


MARKER = "CLUBMATE_VOICE_TURN_ENV"


def find_uv():
    for path in (os.environ.get("UV"), shutil.which("uv"), os.path.expanduser("~/.local/bin/uv"), "/opt/homebrew/bin/uv"):
        if path and os.access(path, os.X_OK):
            return path
    sys.exit("voice needs uv (https://docs.astral.sh/uv/)")


def reexec(engine):
    uv = find_uv()
    withs = [arg for dep in engines.DEPS[engine] for arg in ("--with", dep)]
    os.environ[MARKER] = "1"
    os.execv(uv, [uv, "run", "--quiet", "--python", "3.12", *withs, "--script", os.path.abspath(__file__), *sys.argv[1:]])


def protocol_out():
    out = os.fdopen(os.dup(1), "w", encoding="utf-8")
    os.dup2(2, 1)
    sys.stdout = sys.stderr

    def emit(**ev):
        out.write(json.dumps(ev, ensure_ascii=False) + "\n")
        out.flush()

    return emit


def serve(engine, emit, lines):
    streams = {}
    for raw in lines:
        if not raw.strip():
            continue
        try:
            msg = json.loads(raw)
        except ValueError as e:
            emit(ev="error", message=f"bad request: {e}")
            continue
        op, id, seq = msg.get("op"), msg.get("id"), msg.get("seq")
        try:
            if op == "open":
                streams[id] = engines.Stream()
            elif op == "close":
                streams.pop(id, None)
            elif op == "audio":
                s = streams.setdefault(id, engines.Stream())
                emit(ev="vad", id=id, seq=seq, speech=engine.voice(s, base64.b64decode(msg.get("pcm") or "")))
            elif op == "turn":
                emit(ev="turn", id=id, seq=seq, prob=round(engine.turn(streams.setdefault(id, engines.Stream())), 4))
            else:
                emit(ev="error", id=id, seq=seq, message=f"unknown op {op!r}")
        except Exception as e:
            emit(ev="error", id=id, seq=seq, message=f"{type(e).__name__}: {e}")


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--engine", choices=["onnx", "fake"], required=True)
    a = p.parse_args()
    if a.engine != "fake" and not os.environ.get(MARKER):
        reexec(a.engine)
    emit = protocol_out()
    engine = engines.load(a.engine)
    emit(ev="ready", engine=a.engine)
    serve(engine, emit, sys.stdin.buffer)


if __name__ == "__main__":
    main()
