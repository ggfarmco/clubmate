import math
import struct

DEPS = {
    "qwen": ["mlx-audio==0.6.11"],
}

MODEL = "mlx-community/Qwen3-TTS-12Hz-1.7B-VoiceDesign-8bit"
REVISION = "f90d617701d9f7f4ca499291e0b57f2b3c2fd2ee"
RATE = 24000
SEED = 7
VOICE = "Спокойный мужской голос, около тридцати пяти лет, чистая русская речь без акцента, ровный деловой тон, средний темп."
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
    def __init__(self, model, revision):
        import mlx.core as mx
        from huggingface_hub import snapshot_download
        from mlx_audio.tts.utils import load_model

        self.mx = mx
        self.model = load_model(snapshot_download(model, revision=revision))
        for _ in self.speak(WARMUP):
            pass

    def speak(self, text):
        import numpy as np

        self.mx.random.seed(SEED)
        for result in self.model.generate_voice_design(
            text=text, instruct=VOICE, language="Russian", stream=True, streaming_interval=0.32
        ):
            audio = np.clip(np.array(result.audio, dtype=np.float32), -1.0, 1.0)
            yield (audio * 32767).astype("<i2").tobytes()


def load(name, model, revision):
    if name == "qwen":
        return QwenEngine(model or MODEL, revision or REVISION)
    return FakeEngine()
