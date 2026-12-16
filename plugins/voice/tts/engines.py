import math
import pathlib
import re
import struct

import download

DEPS = {
    "qwen": ["mlx-audio==0.6.11"],
}

MODEL = "mlx-community/Qwen3-TTS-12Hz-1.7B-Base-8bit"
REVISION = "e7dd0585652209fa0d7783659aad4e8a324de11c"
RATE = 24000
SEED = 7
VOICE = pathlib.Path(__file__).with_name("voice.wav")
CYRILLIC = re.compile("[а-яё]", re.IGNORECASE)
WARMUP = "Готово."


class FakeEngine:
    def speak(self, text):
        n = int(RATE * 0.2 * max(1, math.ceil(len(text) / 10)))
        step = RATE // 10
        for start in range(0, n, step):
            yield b"".join(
                struct.pack("<h", int(8000 * math.sin(2 * math.pi * 440 * i / RATE)))
                for i in range(start, min(n, start + step))
            )


class QwenEngine:
    def __init__(self, model, revision, progress):
        import mlx.core as mx
        from mlx_audio.tts.utils import load_model

        self.mx = mx
        self.model = load_model(download.fetch(model, revision, progress))
        for _ in self.speak(WARMUP):
            pass

    def speak(self, text):
        import numpy as np

        self.mx.random.seed(SEED)
        for result in self.model.generate(
            text=text,
            ref_audio=str(VOICE),
            lang_code="Russian" if CYRILLIC.search(text) else "English",
            stream=True,
            streaming_interval=0.32,
        ):
            audio = np.clip(np.array(result.audio, dtype=np.float32), -1.0, 1.0)
            yield (audio * 32767).astype("<i2").tobytes()


def load(name, model, revision, progress):
    if name == "qwen":
        return QwenEngine(model or MODEL, revision or REVISION, progress)
    return FakeEngine()
