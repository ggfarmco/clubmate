import sys
import types

import pytest


class Prompt:
    def __init__(self, initial_prompt):
        self.initial_prompt = initial_prompt


class Result:
    text = " merge в main "


class Session:
    def run(self, audio, language, family):
        self.family = family
        return Result()


class Model:
    def __init__(self, takes_prompt):
        self.takes_prompt = takes_prompt

    def accepts(self, options):
        return self.takes_prompt


@pytest.fixture
def engine(monkeypatch):
    monkeypatch.setitem(sys.modules, "transcribe_cpp", types.SimpleNamespace(WhisperRunOptions=Prompt))
    monkeypatch.setitem(sys.modules, "huggingface_hub", types.SimpleNamespace(hf_hub_download=None))
    monkeypatch.delitem(sys.modules, "transcribe_engine", raising=False)
    import transcribe_engine

    e = transcribe_engine.TranscribeEngine.__new__(transcribe_engine.TranscribeEngine)
    e.session = Session()
    e.stream = transcribe_engine.Stream("ru", "main, merge")
    return e


def test_the_hint_goes_to_a_model_that_takes_a_prompt(engine):
    engine.model = Model(True)

    assert engine.run(engine.stream) == "merge в main"
    assert engine.session.family.initial_prompt == "main, merge"


def test_a_model_that_refuses_the_prompt_runs_without_the_hint(engine):
    engine.model = Model(False)

    assert engine.run(engine.stream) == "merge в main"
    assert engine.session.family is None
