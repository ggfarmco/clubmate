#!/usr/bin/env python3
import math
import random
import struct
import sys
import wave
from pathlib import Path

RATE = 44100
OUT = Path(__file__).resolve().parent.parent / "client" / "Clubmate" / "Sounds"
MALLET = ((1.0, 1.0, 1.0), (3.9, 0.35, 0.45), (9.2, 0.08, 0.2))


def mallet(freq, length, decay, gain, partials=MALLET, attack=0.002):
    count = int(RATE * length)
    out = []
    for i in range(count):
        t = i / RATE
        value = 0.0
        for ratio, level, speed in partials:
            value += level * math.sin(2 * math.pi * freq * ratio * t) * math.exp(-t / (decay * speed))
        edge = min(1.0, t / attack) * min(1.0, (length - t) / 0.01)
        out.append(value * edge * gain)
    return out


def tick(freq, length, gain):
    rng = random.Random(15)
    body = mallet(freq, length, 0.008, gain, partials=((1.0, 1.0, 1.0), (2.76, 0.4, 0.6)), attack=0.001)
    last = 0.0
    for i in range(int(RATE * 0.006)):
        last = 0.6 * last + 0.4 * rng.uniform(-1, 1)
        body[i] += last * gain * 0.25 * (1 - i / (RATE * 0.006))
    return body


def sequence(parts):
    out = []
    for offset, samples in parts:
        start = int(RATE * offset)
        out += [0.0] * max(0, start - len(out))
        for i, value in enumerate(samples):
            if start + i < len(out):
                out[start + i] += value
            else:
                out.append(value)
    return out


def write(name, samples, peak):
    top = max(abs(v) for v in samples) or 1.0
    scale = peak / top
    path = OUT / f"{name}.wav"
    with wave.open(str(path), "wb") as f:
        f.setnchannels(1)
        f.setsampwidth(2)
        f.setframerate(RATE)
        f.writeframes(b"".join(struct.pack("<h", int(max(-1, min(1, v * scale)) * 32767)) for v in samples))
    print(f"{path.name}: {len(samples) / RATE * 1000:.0f} ms, peak {peak}")


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    write("voice-sent", tick(1150, 0.04, 1.0), 0.30)
    low, high = 440.0, 587.33
    ready = sequence([(0.0, mallet(low, 0.11, 0.05, 1.0)), (0.075, mallet(high, 0.11, 0.05, 1.0))])
    write("voice-ready", ready, 0.32)
    asleep = sequence([(0.0, mallet(high, 0.11, 0.05, 1.0)), (0.075, mallet(low, 0.11, 0.05, 1.0))])
    write("voice-asleep", asleep, 0.20)
    muted = ((1.0, 1.0, 1.0), (2.0, 0.25, 0.5))
    write("voice-error", mallet(196.0, 0.12, 0.05, 1.0, partials=muted, attack=0.004), 0.30)


if __name__ == "__main__":
    sys.exit(main())
