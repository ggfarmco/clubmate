import os
import pathlib
import threading
import time


def disk_bytes(folder):
    total = 0
    for path in pathlib.Path(folder).glob("*"):
        try:
            st = path.stat()
        except OSError:
            continue
        total += min(st.st_size, st.st_blocks * 512)
    return total


class Progress:
    def __init__(self, total, emit, clock=time.monotonic):
        self.total, self.emit, self.clock = total, emit, clock
        self.first = None

    def report(self, got):
        now = self.clock()
        if self.first is None:
            self.first = (now, got)
        since, start = self.first
        ev = {"got": min(got, self.total), "total": self.total}
        if now - since >= 3 and got > start:
            ev["left"] = max(1, int((self.total - got) * (now - since) / (got - start)))
        self.emit(**ev)


def watch(folder, total, emit, stop):
    progress = Progress(total, emit)
    while not stop.is_set():
        got = disk_bytes(folder)
        if got < total:
            progress.report(got)
        stop.wait(1)


def repo_bytes(repo, revision):
    from huggingface_hub import HfApi

    info = HfApi().model_info(repo, revision=revision, files_metadata=True, timeout=10)
    return sum({f.blob_id: f.size or 0 for f in info.siblings}.values())


def fetch(repo, revision, emit):
    from huggingface_hub import constants, snapshot_download
    from huggingface_hub.file_download import repo_folder_name

    blobs = os.path.join(constants.HF_HUB_CACHE, repo_folder_name(repo_id=repo, repo_type="model"), "blobs")
    stop = threading.Event()

    def run():
        try:
            total = repo_bytes(repo, revision)
        except Exception as e:
            print(f"model size: {e}", flush=True)
            return
        watch(blobs, total, emit, stop)

    thread = threading.Thread(target=run, daemon=True)
    thread.start()
    try:
        return snapshot_download(repo, revision=revision)
    finally:
        stop.set()
        thread.join(2)
