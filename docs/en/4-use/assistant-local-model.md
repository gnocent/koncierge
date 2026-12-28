# The assistant with a local model

The assistant talks to any OpenAI-compatible endpoint: a model served on your network fits, and nothing then leaves your
premises. This page says how to plug it in, and what a trial on a processor alone gave.

## Plugging a local server

An example with [Ollama](https://ollama.com) on the same machine:

```yaml
assistant:
  url: http://127.0.0.1:11434/v1
  model: qwen2.5:7b
  label: "Qwen 2.5 7B (local)"
  timeout: 9m
  language: en
```

No key is asked (`api_key_file` stays empty). Two settings of the server matter before the first trial:

- **The context window.** A question leaves with the instructions and the description of the tools: about 71,000 tokens
  measured on 0.60, and up to 94,000 at the end of a question in several steps. A smaller window cuts this text; set it
  to 131,072 (`num_ctx`).
- **The number of threads.** In a container limited to a part of the cores, the server of the trial started one thread
  per core of the host: 0.1 to 0.2 token per second. Set to the number of cores given (`num_thread`), the same model
  writes 9 tokens per second.

With Ollama, both are set in a derived model:

```text
FROM qwen2.5:7b
PARAMETER num_ctx 131072
PARAMETER num_thread 12
```

## What the trial gave

Trial of December 14, 2026: Koncierge 0.37, simulated cluster `demo`, Qwen 2.5 7B served by Ollama on 12 cores of a
processor of 2019, without a graphics card. Eight questions of everyday use, a limit of 9 minutes.

| Measure | Result |
|---|---|
| Reading the question (8,200 tokens) | about 4 minutes at each round |
| Writing the answer | 9 tokens per second |
| Answers given before the limit | 5 of 8, in 25 seconds to 5 minutes |
| Questions where a tool was called | 1 of 8 (then the limit was passed) |
| Answers that lean on a reading of the cluster | 0 of 8 |
| Answers with a drawing | 0 of 8 |

A model of this size describes the tool to call instead of calling it: it does not read the cluster, and its answers
stay general. **On a processor alone, with a model of 7 billion parameters, the assistant is not usable.**

The trial was not played again since. 0.60 sends about nine times more tokens, as the assistant has more tools: at the
same reading speed, one round would take about 35 minutes (computed, not measured).

What the trial does not say: how a larger model or a server with a graphics card behaves, neither measured. A local
model is to be chosen on how it holds tool calls, then on its reading speed.

## See also

- [The assistant](assistant.md)
- [Configuration](../3-configure/yaml-and-database.md)
- [Voice dictation](voice-dictation.md)
