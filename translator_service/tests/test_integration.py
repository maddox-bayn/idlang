"""Exercise the deployed HTTP routes independently of checkpoint downloads."""
import io
from unittest.mock import Mock

import pytest
from fastapi.testclient import TestClient

import backup_backend as backend


@pytest.fixture
def client(monkeypatch):
    monkeypatch.setattr(backend, "capabilities", {lang: {"recognition": True, "playback": True} for lang in ("English", "Idoma")})
    nmt = Mock(unsupported=None, warning=None)
    nmt.translate.return_value = {
        "translation": "Olé", "source_lang": "English", "target_lang": "Idoma",
        "timestamp": "2026-01-01", "model": "test-checkpoint",
    }
    asr = Mock()
    asr.transcribe.return_value = {
        "transcription": "house", "language": "English", "timestamp": "2026-01-01",
    }
    tts = Mock()
    tts.synthesize.side_effect = lambda *_: io.BytesIO(b"wave fixture")
    tts.voice_warning.return_value = "English substitute voice"
    monkeypatch.setattr(backend, "get_lazy_translation_service", lambda: nmt)
    monkeypatch.setattr(backend, "get_lazy_asr_service", lambda: asr)
    monkeypatch.setattr(backend, "get_lazy_tts_service", lambda: tts)
    return TestClient(backend.app)


@pytest.mark.parametrize("prefix", ["", "/api"])
def test_translation_contract(client, prefix):
    result = client.post(prefix + "/translate", json={"text": "house"})
    assert result.status_code == 200
    assert result.json()["source"] == "model"
    assert "confidence" not in result.json()
    assert client.post(prefix + "/translate", json={"text": ""}).status_code == 422


def test_voice_substitution_is_reported(client):
    voice = client.post("/synthesize", json={"text": "Olé", "target_lang": "Idoma"})
    assert voice.headers["x-voice-warning"] == "English substitute voice"
    pipeline = client.post("/pipeline", data={"source_lang": "English"},
                           files={"audio": ("clip.wav", b"sample", "audio/wav")})
    assert pipeline.status_code == 200
    assert pipeline.json()["voice_warning"] == voice.headers["x-voice-warning"]


def test_readiness_distinguishes_unavailable_model(client, monkeypatch):
    assert client.get("/ready").status_code == 200
    monkeypatch.setattr(backend, "get_lazy_translation_service", lambda: Mock(unsupported="missing token"))
    assert client.get("/ready").status_code == 503
    assert client.get("/health").status_code == 200
