# Voice dictation

Speak to the assistant instead of typing: a local speech-to-text model writes the text into the draft.

The assistant panel can take speech: a microphone button records, the sound goes to a transcription endpoint, and the text
is inserted at the cursor of the draft. In hands-free mode (the default, see below) the question then leaves by itself;
with the mode off, nothing is ever sent without you. Dictation exists only if the assistant is configured (`assistant.url`
and `assistant.model`) and `assistant.transcription` is set; otherwise the button does not appear.

```yaml
assistant:
  transcription:
    url: http://speaches:8000/v1
    model: Systran/faster-whisper-small
    api_key_file: stt.key   # optional
    language: en
```

Koncierge calls `<url>/audio/transcriptions` (OpenAI format): give the base only, `/v1`. The transcription server is
separate from the chat model.

**Hands-free.** One click on the microphone, then nothing more to touch: speak, then stop. After about one second of
silence the recording stops by itself, the transcribed text shows in the draft, and the question is sent after
3 seconds. During that delay, `Esc`, "Fix", a click or a keystroke in the field cancel the sending and keep the text;
"Send" or `Enter` send at once. The red square stops the recording without waiting for the silence; the question is then sent the same way.

Nothing leaves by itself when the recording reaches its one-minute limit, when nothing was heard, when the transcription
model does not answer or when the panel was closed in the meantime: the text stays in the draft. The silence only counts
once speech was heard, so you can think before you speak. In a noisy room the silence is not detected: a line says so
after 20 seconds, and the red square ends the dictation.

The mode is turned off in the account menu (top right), "Hands-free dictation" box. The choice stays in this browser,
because it depends on the microphone and the room. With the box unchecked, a second click stops the recording and the
text is put in the draft without being sent.

**Compatible servers.** [Speaches](https://speaches.ai) (image `ghcr.io/speaches-ai/speaches:latest-cpu`) is the one of
the lab (`lab/compose.yaml`, profile `dictee`). Any server that exposes `/v1/audio/transcriptions` the OpenAI way should
fit, for instance vLLM or Ollama with an audio model; those two have not been tried.

**HTTPS or localhost.** A browser allows the microphone only on an HTTPS page or on `localhost`. For a Koncierge on a
remote host without HTTPS, open a tunnel and visit the local address:

```text
ssh -L 8090:127.0.0.1:8090 <host>
```

then `http://localhost:8090`.

**Offline.** The server downloads its model on first use. Without network access: on a connected machine, download the
model, copy it into the cache volume of the server (for Speaches, `/home/ubuntu/.cache/huggingface/hub` in the
container), then start the server with `HF_HUB_OFFLINE=1`.

**Lab.** `KONCIERGE_LAB_CONFIG=./koncierge-dictee.yaml docker compose -f lab/compose.yaml --profile koncierge
--profile dictee up -d --build` starts Speaches and a Koncierge configured for dictation; the ordinary lab does not change.

**What is logged.** The audit log keeps the duration and the size of each dictation, never the sound or the text. The
sound (2 MiB at most) is relayed as is to the transcription server and is not kept by Koncierge.

## See also

- [The assistant with a local model](assistant-local-model.md)
- [The assistant](assistant.md)
- [Read aloud](read-aloud.md)
- [Configuration](../3-configure/yaml-and-database.md)
