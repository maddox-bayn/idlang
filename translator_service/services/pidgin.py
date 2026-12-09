"""Optional English-to-Nigerian-Pidgin output using independently approved weights."""
import io
import os
from functools import lru_cache

from config import DEVICE


@lru_cache(maxsize=1)
def translator():
    from transformers import AutoModelForSeq2SeqLM, AutoTokenizer
    repo = os.environ["NMT_PIDGIN_MODEL"]
    revision = os.environ["NMT_PIDGIN_REVISION"]
    tokenizer = AutoTokenizer.from_pretrained(repo, revision=revision)
    model = AutoModelForSeq2SeqLM.from_pretrained(repo, revision=revision).eval().to(DEVICE)
    return tokenizer, model


def translate(text):
    import torch
    tokenizer, model = translator()
    options = {}
    if hasattr(tokenizer, "src_lang"):
        tokenizer.src_lang = "eng_Latn"
        target = tokenizer.convert_tokens_to_ids("pcm_Latn")
        if target is None or target == tokenizer.unk_token_id:
            raise ValueError("Checkpoint lacks the target language token")
        options["forced_bos_token_id"] = target
    inputs = tokenizer(text, return_tensors="pt")
    if inputs.input_ids.shape[-1] > 512:
        raise ValueError("Pidgin translation supports short messages")
    with torch.inference_mode():
        tokens = model.generate(**inputs.to(DEVICE), **options, max_new_tokens=512)
    return tokenizer.decode(tokens[0], skip_special_tokens=True).strip()


@lru_cache(maxsize=1)
def voice():
    from transformers import AutoTokenizer, VitsModel
    repo = os.environ["TTS_PIDGIN_MODEL"]
    revision = os.environ["TTS_PIDGIN_REVISION"]
    return (AutoTokenizer.from_pretrained(repo, revision=revision),
            VitsModel.from_pretrained(repo, revision=revision).eval().to(DEVICE))


def synthesize(text):
    import soundfile as sf
    import torch
    tokenizer, model = voice()
    with torch.inference_mode():
        wave = model(**tokenizer(text, return_tensors="pt").to(DEVICE)).waveform
    output = io.BytesIO()
    sf.write(output, wave[0].cpu().numpy(), model.config.sampling_rate, format="WAV")
    output.seek(0)
    return output
