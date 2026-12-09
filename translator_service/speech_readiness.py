"""Probe each operator-approved speech checkpoint independently on service startup."""
import os
import re
import threading
import wave
from pathlib import Path
from config import ModelIDs

languages = ("English", "Idoma")
capabilities = {lang: {"recognition": False, "playback": False} for lang in languages}


capabilities["Nigerian Pidgin"] = {"recognition": False, "translation": False, "playback": False}

def verify_speech(get_asr, get_tts):
    for language in languages:
        for stage, prefix in (("recognition", "ASR"), ("playback", "TTS")):
            key = prefix + "_" + language.upper()
            model = getattr(ModelIDs, key)
            revision = os.getenv(key + "_REVISION", "")
            if not re.fullmatch(r"[a-f0-9]{40}", revision):
                continue
            if os.getenv(key + "_APPROVED") != model + "@" + revision:
                continue
            if language == "Idoma" and model in ("facebook/wav2vec2-xls-r-300m", "microsoft/speecht5_tts"):
                continue
            try:
                expected = os.environ[key + "_PROBE_TEXT"].strip()
                if not expected:
                    continue
                if stage == "recognition":
                    clip = Path(os.environ[key + "_PROBE_WAV"]).read_bytes()
                    heard = get_asr().transcribe(clip, language)
                    passed = heard.get("transcription", "").strip().casefold() == expected.casefold()
                else:
                    audio = get_tts().synthesize(expected, language)
                    with wave.open(audio, "rb") as wav:
                        passed = wav.getnframes() > 0 and not get_tts().voice_warning(language)
                capabilities[language][stage] = passed
            except Exception:
                capabilities[language][stage] = False

    from services import pidgin
    for key, stage in (("NMT_PIDGIN","translation"), ("TTS_PIDGIN","playback")):
        revision = os.getenv(key + "_REVISION","")
        model = os.getenv(key + "_MODEL","")
        if not model or not re.fullmatch(r"[a-f0-9]{40}", revision) or os.getenv(key + "_APPROVED") != model+"@"+revision:
            continue
        try:
            text = os.environ[key + "_PROBE_TEXT"].strip()
            if stage == "translation":
                expected = os.environ[key + "_EXPECTED"].strip()
                passed = bool(text and expected) and pidgin.translate(text).casefold() == expected.casefold()
            else:
                with wave.open(pidgin.synthesize(text), "rb") as audio:
                    passed = bool(text) and audio.getnframes() > 0
            capabilities["Nigerian Pidgin"][stage] = passed
        except Exception:
            capabilities["Nigerian Pidgin"][stage] = False


def start_speech_probes(get_asr, get_tts):
    threading.Thread(target=verify_speech, args=(get_asr, get_tts), daemon=True).start()
