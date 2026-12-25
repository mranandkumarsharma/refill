# Refill

**One voice note in, a filled position out.**

A store manager says: "Two sales staff left. I need replacements by Monday,
same as last time." Refill finds the last job, checks the terms with them, and
messages 40 suitable people from the store's bench at the same time. An AI
agent holds each conversation in English or Hindi. People who say yes get an
interview, the next ones go on a waiting list, and if someone cancels, the
list moves up. Each interview gets a private video room, with the person's
resume beside the call. Everyone messaged can also talk with the manager in one
group chat. The manager decides who is hired.

This is a working prototype. **All 200 people and their resumes are
invented, and no real messages are sent.**

## Run it

You need Go 1.27, Chrome, and [Ollama](https://ollama.com) with `qwen3.5:9b`.

```bash
./start.sh                       # opens http://127.0.0.1:8790
```

| Setting | What it does |
|---|---|
| `REFILL_LLM=none` | Runs on the plain rules, without a model |
| `REFILL_LLM=groq` or `gemini` | Uses that service, with `GROQ_API_KEY` or `GEMINI_API_KEY`. Chats are then sent to it. Not tested yet |
| `REFILL_MODEL=name` | Uses another model |
| `-speed 100` | How many times faster than real life people reply |
| `-seed 336` | Which 200 invented people to use, for new data |

Arya can speak. `voice/setup.sh` installs a natural voice
([Kokoro](https://huggingface.co/hexgrad/Kokoro-82M), Apache 2.0, about 350 MB)
that runs on this machine. Without it, the browser's own voice is used.

The model takes 7 to 12 GB of memory while it is in use. It is unloaded when
Refill stops, or after 5 minutes without use.

The page is set in [Anek](https://github.com/EkType/Anek), which has English
and Hindi in one family. It is included, under the Open Font License.

By default the model runs on this machine. The voice button uses Chrome's
speech recognition, which sends the audio to Google. Typing doesn't.

## Check it

```bash
go test ./...                    # about 40 seconds
./bin/refill eval                # how well the model reads labelled replies
./bin/refill compare             # against calling down the list, simulated
```

How it works, and why: [docs/DESIGN.md](docs/DESIGN.md).

Built by directing an AI coding agent (Claude Code).
