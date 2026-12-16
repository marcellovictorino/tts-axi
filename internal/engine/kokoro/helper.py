"""tts-axi's Kokoro helper: speaks a batch of English lines with Kokoro 82M v1.0.

Reads one JSON job on stdin:
  {"model": "/path/to/model-folder", "speed": 1.0,
   "items": [{"text": "...", "voice": "af_heart", "out": "/path/0001.wav"}]}
and prints one JSON line per event on stdout, like the other helpers. The
folder holds hexgrad/Kokoro-82M's config.json, kokoro-v1_0.pth and
voices/<voice>.pt. A voice's first letter picks the accent: a for American,
b for British. Everything runs on this Mac's CPU.
"""
import json
import os
import re
import sys
import time
import wave

REPO = "hexgrad/Kokoro-82M"
RATE = 24000  # Kokoro's output sample rate
# Kokoro's decoder memory grows with the length of each piece it speaks (a
# 20-second paragraph in one piece peaked at 2.5 GB), while its voices are
# weak on pieces under 10 to 20 tokens and best at 100 to 200 (the model's
# VOICES.md). So a line is cut at sentence ends into pieces of up to PIECE
# characters, a sentence longer than that standing alone.
SENTENCE_END = re.compile(r"(?<=[.!?])\s+")
PIECE = 200
PEAK = 0.89  # -1 dBFS


def pieces(text):
    out = []
    for sentence in SENTENCE_END.split(text.strip()):
        if out and len(out[-1]) + 1 + len(sentence) <= PIECE:
            out[-1] += " " + sentence
        else:
            out.append(sentence)
    return "\n".join(out)


def emit(**record):
    print(json.dumps(record, sort_keys=True), flush=True)


def write_wav(path, samples):
    import numpy as np

    pcm = (np.clip(samples, -1.0, 1.0) * 32767).astype("<i2")
    with wave.open(path, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(RATE)
        w.writeframes(pcm.tobytes())


def main():
    job = json.load(sys.stdin)
    folder = job["model"]
    import numpy as np
    import torch
    import torch.utils.serialization
    from kokoro import KModel, KPipeline

    # kokoro calls torch.load itself; with mmap on, the 327 MB checkpoint is
    # mapped from disk instead of read into a second copy beside the model.
    torch.utils.serialization.config.load.mmap = True

    # Four threads leave cores free for the rest of the Mac; PyTorch would
    # otherwise take every core.
    torch.set_num_threads(4)
    start = time.monotonic()
    # Both files are loaded by kokoro with torch.load(weights_only=True), which
    # refuses anything in the pickle beyond plain tensors.
    model = KModel(
        repo_id=REPO,
        config=os.path.join(folder, "config.json"),
        model=os.path.join(folder, "kokoro-v1_0.pth"),
    ).eval()
    pipelines = {}
    emit(event="loaded", load_s=time.monotonic() - start, unit="cpu")
    speed = float(job.get("speed") or 1.0)
    for i, item in enumerate(job["items"]):
        t = time.monotonic()
        voice = item["voice"]
        accent = voice[:1]
        if accent not in ("a", "b"):
            raise ValueError("voice %r is not an American (a) or British (b) English voice" % voice)
        if accent not in pipelines:
            pipelines[accent] = KPipeline(lang_code=accent, repo_id=REPO, model=model)
        pack = os.path.join(folder, "voices", voice + ".pt")
        with torch.inference_mode():
            chunks = [
                r.audio.numpy().reshape(-1)
                for r in pipelines[accent](pieces(item["text"]), voice=pack, speed=speed, split_pattern=r"\n+")
                if r.audio is not None
            ]
        if not chunks:
            raise RuntimeError("the model produced no audio for line %d" % (i + 1))
        audio = np.concatenate(chunks)
        # Kokoro's voices peak 1 to 8 dB below full scale, and on the same
        # text their average level was 3 to 8 dB under Hugh's, who peaks near
        # full scale. Each line is raised to peak at PEAK so a script mixing
        # Kokoro and Phonon voices stays even.
        top = float(np.max(np.abs(audio)))
        if top > 0:
            audio = audio * (PEAK / top)
        part = item["out"] + ".part.wav"
        write_wav(part, audio)
        os.replace(part, item["out"])  # never leave half a file under the real name
        emit(event="item", index=i, audio_s=len(audio) / RATE, gen_s=time.monotonic() - t)
    emit(event="done")


if __name__ == "__main__":
    try:
        main()
    except Exception as e:
        emit(event="error", message=f"{type(e).__name__}: {e}")
        sys.exit(1)
