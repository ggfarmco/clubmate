import base64
import json
import pathlib
import struct
import subprocess
import sys

import pytest


SERVER = pathlib.Path(__file__).with_name("server.py")


@pytest.fixture
def server():
    proc = subprocess.Popen([sys.executable, str(SERVER), "--engine", "fake"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    yield proc
    proc.kill()
    proc.wait()


def send(proc, **msg):
    proc.stdin.write(json.dumps(msg) + "\n")
    proc.stdin.flush()
    return json.loads(proc.stdout.readline())


def pcm(frames, level):
    return base64.b64encode(struct.pack("<h", level) * 512 * frames).decode()


def test_chunks_get_one_flag_per_frame_and_a_turn_score(server):
    assert json.loads(server.stdout.readline()) == {"ev": "ready", "engine": "fake"}
    server.stdin.write(json.dumps({"op": "open", "id": "u1"}) + "\n")
    assert send(server, op="audio", id="u1", seq=1, pcm=pcm(2, 0)) == {"ev": "vad", "id": "u1", "seq": 1, "speech": "00"}
    half = base64.b64encode(struct.pack("<h", 9000) * 256).decode()
    assert send(server, op="audio", id="u1", seq=2, pcm=half)["speech"] == ""
    assert send(server, op="audio", id="u1", seq=3, pcm=pcm(3, 9000))["speech"] == "111"
    assert send(server, op="turn", id="u1", seq=4) == {"ev": "turn", "id": "u1", "seq": 4, "prob": 0.9}
