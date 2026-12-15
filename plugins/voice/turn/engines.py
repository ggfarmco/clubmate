import hashlib
import os
import urllib.request

import numpy as np

DEPS = {
    "onnx": ["onnxruntime==1.32.0", "numpy==2.5.5", "transformers==5.27.1", "huggingface-hub==2.7.0"],
}

RATE = 16000
FRAME = 512
CONTEXT = 64
WINDOW = 8 * RATE
SPEECH_ON = 0.5
SPEECH_OFF = 0.35
FAKE_LOUD = 1000

VAD_URL = "https://raw.githubusercontent.com/snakers4/silero-vad/63d4a2a7bfce8cd9bb39ed8fa0afcb5236d73e01/src/silero_vad/data/silero_vad.onnx"
VAD_SHA256 = "f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31"
TURN_REPO = "pipecat-ai/smart-turn-v3"
TURN_FILE = "smart-turn-v3.2-cpu.onnx"
TURN_REVISION = "f766f81d3cfdf7737ac64aad813d91bbfd56bf93"
TURN_SHA256 = "2bb026316b14a660486a75b1733cd3fbab8c2fd0314dc9af7be49f8cca967e4f"


class Stream:
    def __init__(self):
        self.rest = b""
        self.audio = np.zeros(0, dtype=np.float32)
        self.speech = False
        self.state = np.zeros((2, 1, 128), dtype=np.float32)
        self.context = np.zeros(CONTEXT, dtype=np.float32)

    def frames(self, pcm):
        data = self.rest + pcm
        n = len(data) // (2 * FRAME) * 2 * FRAME
        self.rest = data[n:]
        samples = np.frombuffer(data[:n], dtype="<i2").astype(np.float32) / 32768
        self.audio = np.concatenate([self.audio, samples])[-WINDOW:]
        return [samples[i : i + FRAME] for i in range(0, len(samples), FRAME)]

    def flag(self, prob):
        self.speech = prob >= SPEECH_ON or (self.speech and prob >= SPEECH_OFF)
        return "1" if self.speech else "0"


class FakeEngine:
    def voice(self, s, pcm):
        return "".join(s.flag(1.0 if np.abs(f).max(initial=0) * 32768 > FAKE_LOUD else 0.0) for f in s.frames(pcm))

    def turn(self, s):
        return 0.9


class OnnxEngine:
    def __init__(self, cache):
        import onnxruntime as ort
        from huggingface_hub import hf_hub_download
        from transformers import WhisperFeatureExtractor

        opts = ort.SessionOptions()
        opts.execution_mode = ort.ExecutionMode.ORT_SEQUENTIAL
        opts.inter_op_num_threads = 1
        opts.intra_op_num_threads = 1
        opts.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_ALL
        self.vad = ort.InferenceSession(fetch(VAD_URL, VAD_SHA256, cache), sess_options=opts, providers=["CPUExecutionProvider"])
        turn = verified(hf_hub_download(TURN_REPO, TURN_FILE, revision=TURN_REVISION), TURN_SHA256)
        self.smart = ort.InferenceSession(turn, sess_options=opts, providers=["CPUExecutionProvider"])
        self.extractor = WhisperFeatureExtractor(chunk_length=8)
        self.turn(Stream())

    def voice(self, s, pcm):
        out = []
        for f in s.frames(pcm):
            x = np.concatenate([s.context, f])[None, :]
            prob, s.state = self.vad.run(None, {"input": x, "state": s.state, "sr": np.array(RATE, dtype=np.int64)})
            s.context = f[-CONTEXT:]
            out.append(s.flag(float(prob.flatten()[0])))
        return "".join(out)

    def turn(self, s):
        audio = s.audio[-WINDOW:]
        audio = np.pad(audio, (WINDOW - len(audio), 0))
        feats = self.extractor(
            audio,
            sampling_rate=RATE,
            return_tensors="np",
            padding="max_length",
            max_length=WINDOW,
            truncation=True,
            do_normalize=True,
        ).input_features.astype(np.float32)
        return float(self.smart.run(None, {"input_features": feats})[0].flatten()[0])


def load(name):
    if name == "fake":
        return FakeEngine()
    return OnnxEngine(os.path.expanduser("~/Library/Caches/clubmate/voice-turn"))


def fetch(url, sha256, cache):
    path = os.path.join(cache, sha256 + ".onnx")
    if not os.path.exists(path):
        os.makedirs(cache, exist_ok=True)
        tmp = path + ".part"
        with urllib.request.urlopen(url, timeout=60) as r, open(tmp, "wb") as f:
            while block := r.read(1 << 20):
                f.write(block)
        verified(tmp, sha256)
        os.replace(tmp, path)
    return verified(path, sha256)


def verified(path, sha256):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            h.update(block)
    if h.hexdigest() != sha256:
        raise ValueError(f"{os.path.basename(path)}: sha256 {h.hexdigest()} does not match the pinned {sha256}")
    return path
