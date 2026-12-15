import base64
import json
import pathlib
import subprocess
import sys

import pytest


SERVER = pathlib.Path(__file__).with_name("server.py")


@pytest.fixture
def server():
    proc = subprocess.Popen(
        [sys.executable, str(SERVER), "--engine", "fake"],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        text=True,
    )
    yield proc
    proc.kill()
    proc.wait()


def send(proc, **msg):
    proc.stdin.write(json.dumps(msg) + "\n")
    proc.stdin.flush()


def read(proc):
    return json.loads(proc.stdout.readline())


def test_speak_streams_audio_then_ends(server):
    assert read(server) == {"ev": "ready", "engine": "fake", "rate": 24000}
    send(server, op="speak", id="s1", text="Привет")
    total = 0
    while (ev := read(server))["ev"] == "audio":
        assert ev["id"] == "s1"
        total += len(base64.b64decode(ev["pcm"]))
    assert ev == {"ev": "end", "id": "s1"}
    assert total == 24000 * 0.2 * 2


def test_cancel_stops_a_speech(server):
    read(server)
    send(server, op="speak", id="s1", text="x" * 4000)
    send(server, op="cancel", id="s1")
    send(server, op="speak", id="s2", text="да")
    ids = []
    while (ev := read(server))["ev"] != "end":
        ids.append(ev["id"])
    assert ev["id"] == "s2"
    assert ids.count("s1") < 400
