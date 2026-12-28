# Read aloud

The explanations of the screens and the answers of the assistant can be read aloud, sentence by sentence.

**Turn it on.** In the account menu (top right), tick "Read aloud", or press the speaker of an explanation. The choice stays
in this browser. The box appears only if a voice exists. `Esc` silences the voice, the microphone of the dictation too.

**Which voices.** Two sources, in this order:

1. The voice of the server, if the administrator configured one (below). It is the one everybody hears.
2. Otherwise, a voice installed in your browser, in the language of the interface. A voice that works online is never
   used: the text would leave your machine.

```yaml
assistant:
  url: http://llm:8000/v1
  model: my-model
  speech:
    url: http://kokoro:8880/v1
    model: kokoro
    voice: ff_siwis         # the voice of every language, except those named below
    voices: {en: af_heart}  # optional: a voice for a language of the interface (en or fr)
    api_key_file: tts.key   # optional
```

Koncierge calls `<url>/audio/speech` (OpenAI format, mp3 asked): give the base only, `/v1`. `model` and `voice` are required
with `url`, and the voice goes with `assistant.url`. The key file is read at start and never shown nor exported. Empty by
default: the voice of the browser is used. Nothing to choose on the screen: the voice is the one of the administrator.

**The voice to start with: Kokoro**, served by [Kokoro-FastAPI](https://github.com/remsky/Kokoro-FastAPI). Its voices are in the image:
nothing to download afterwards, it works with no access to the Internet and on a plain processor.

```sh
docker run -d --restart unless-stopped -p 8880:8880 ghcr.io/remsky/kokoro-fastapi-cpu:v0.11.0
```

Allow 2 GB of memory, and one to three seconds before the first word on a machine that is free: the voice takes several cores while
it computes. On a machine with many cores, shared with other programs, add `-e OMP_NUM_THREADS=12`: a third less time in our trial,
on 36 cores. To keep the wait short, Koncierge sends a short beginning of the sentence, prepares the rest during the reading, and
keeps the last sounds: an explanation read before, even by someone else, starts at once. “The voice is coming…” shows during the
wait. To give each language its own voice, name it in `voices`; `voice` reads the others. Tried with `ff_siwis` in French and `af_heart` in English.

Faster, but less clear: Piper, through [speaches](https://github.com/speaches-ai/speaches), with `model: speaches-ai/piper-fr_FR-siwis-medium`
and `voice: siwis`. Keep the model in memory (`WHISPER__TTL=-1`), or the first sentence after a pause waits for it to load.

**What is said.** Units and abbreviations are said in full: “1.5 msg/s” becomes “1.5 messages per second”, “5 d 21 h” “5 days 21 hours”,
and the dots in the name of a topic are not said. In French, numbers are said in words (“93 %” becomes “quatre-vingt-treize pour cent”),
and a colon or a semicolon makes a real pause. The screen itself does not change.

If the voice of the server does not answer, the reading stops and a line says so once; the voice of the browser never takes
over (one voice per reading), and the screen stays in place.

**What leaves, and where.** Each sentence (in several parts when it is long) goes to your speech server, through Koncierge, and the sound
(2 MiB at most) comes back. Koncierge keeps the last sounds in its memory only (32 MiB at most, lost when it stops), never the text.
The audit log keeps the length and the duration, one line a minute at most for each person, never the text. A redirection to another host is refused.

## See also

- [The assistant](assistant.md)
- [Voice dictation](voice-dictation.md)
