# /// script
# requires-python = ">=3.11,<3.13"
# dependencies = []
# [tool.uv]
# exclude-newer = "2026-12-15T00:00:00Z"
# ///
import argparse
import base64
import json
import os
import queue
import shutil
import sys
import threading

import engines


MARKER = "CLUBMATE_VOICE_TTS_ENV"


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
    lock = threading.Lock()

    def emit(**ev):
        with lock:
            out.write(json.dumps(ev, ensure_ascii=False) + "\n")
            out.flush()

    return emit


class Speaker:
    def __init__(self, engine, emit):
        self.engine, self.emit = engine, emit
        self.jobs = queue.Queue()
        self.cancelled = set()
        self.lock = threading.Lock()
        threading.Thread(target=self.run, daemon=True).start()

    def speak(self, id, text):
        with self.lock:
            self.cancelled.discard(id)
        self.jobs.put((id, text))

    def cancel(self, id):
        with self.lock:
            self.cancelled.add(id)

    def stopped(self, id):
        with self.lock:
            return id in self.cancelled

    def run(self):
        while True:
            id, text = self.jobs.get()
            if self.stopped(id):
                continue
            try:
                for pcm in self.engine.speak(text):
                    if self.stopped(id):
                        break
                    self.emit(ev="audio", id=id, pcm=base64.b64encode(pcm).decode())
                else:
                    self.emit(ev="end", id=id)
            except Exception as e:
                self.emit(ev="error", id=id, message=f"{type(e).__name__}: {e}")


def serve(speaker, emit, lines):
    for raw in lines:
        if not raw.strip():
            continue
        try:
            msg = json.loads(raw)
        except ValueError as e:
            emit(ev="error", message=f"bad request: {e}")
            continue
        op, id = msg.get("op"), msg.get("id")
        if op == "speak":
            speaker.speak(id, msg.get("text") or "")
        elif op == "cancel":
            speaker.cancel(id)
        else:
            emit(ev="error", id=id, message=f"unknown op {op!r}")


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--engine", choices=["qwen", "fake"], required=True)
    p.add_argument("--model")
    p.add_argument("--revision")
    a = p.parse_args()
    if a.engine != "fake" and not os.environ.get(MARKER):
        reexec(a.engine)
    emit = protocol_out()
    engine = engines.load(a.engine, a.model, a.revision, lambda **p: emit(ev="loading", **p))
    emit(ev="ready", engine=a.engine, rate=engines.RATE)
    serve(Speaker(engine, emit), emit, sys.stdin.buffer)


if __name__ == "__main__":
    main()
