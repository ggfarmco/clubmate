import download


def test_progress_estimates_the_time_left_from_the_rate():
    events = []
    times = iter([0, 10])
    progress = download.Progress(1000, lambda **ev: events.append(ev), clock=lambda: next(times))
    progress.report(100)
    progress.report(400)
    assert events == [{"got": 100, "total": 1000}, {"got": 400, "total": 1000, "left": 20}]


def test_disk_bytes_counts_partial_files(tmp_path):
    (tmp_path / "a").write_bytes(b"x" * 4096)
    (tmp_path / "b.incomplete").write_bytes(b"x" * 4096)
    assert download.disk_bytes(tmp_path) == 8192
