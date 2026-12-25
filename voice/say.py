"""Arya's voice. Reads one JSON request a line, and answers each with the
length of a WAV file (4 bytes) and the file itself. It ends when its input
does, so it never outlives the server."""
import io, json, os, struct, sys, wave

here = os.path.dirname(os.path.abspath(__file__))
out = os.fdopen(os.dup(1), "wb")
os.dup2(2, 1)  # anything a library prints must not end up in the sound

import numpy as np
from kokoro_onnx import Kokoro

voice = Kokoro(f"{here}/model/kokoro-v1.0.onnx", f"{here}/model/voices-v1.0.bin")


def speak(text, name, speed):
    hindi = any("\u0900" <= c <= "\u097f" for c in text)
    lang = "hi" if hindi else "en-gb" if name.startswith("b") else "en-us"
    sound, rate = voice.create(text, voice="hf_alpha" if hindi else name, speed=speed, lang=lang)
    ease = min(len(sound), rate // 50)  # 20 ms, so it doesn't start or end with a click
    sound[:ease] *= np.linspace(0, 1, ease)
    sound[-ease:] *= np.linspace(1, 0, ease)
    f = io.BytesIO()
    with wave.open(f, "wb") as w:
        w.setnchannels(1), w.setsampwidth(2), w.setframerate(rate)
        w.writeframes((np.clip(sound, -1, 1) * 32767).astype("<i2").tobytes())
    return f.getvalue()


for line in sys.stdin:
    try:
        r = json.loads(line)
        data = speak(r["text"], r["voice"], r.get("speed", 1.0))
    except Exception as e:
        print("voice:", e, file=sys.stderr)
        data = b""
    out.write(struct.pack("<I", len(data)) + data)
    out.flush()
