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

![The page while Refill works: one place is held, one waits while the manager decides on pay, and a green bar says the server is back after being killed](docs/img/pay.png)

*Fatima asks for more than the job pays, so Arya asks the manager. The green bar:
the server had just been killed, and carried on from the same point.*

This is a working prototype. **All 200 people and their resumes are
invented, and no real messages are sent.**

## Run it

You need [Go](https://go.dev/dl/) 1.27 and Chrome. This runs on plain rules, without
an AI model:

```bash
git clone https://github.com/mranandkumarsharma/refill.git && cd refill
REFILL_LLM=none ./start.sh       # opens http://127.0.0.1:8790
```

The first start downloads and compiles a database library, which took under 4
minutes on a busy laptop. After that it starts in seconds, and the whole story
below takes about a minute.

Press the example sentence, then type "yes". Then try **Kill the server**,
**Someone cancels**, or click any blue square and answer as that person.

**With the AI model**, which understands far more of what people write, install
[Ollama](https://ollama.com), run `ollama pull qwen3.5:9b`, and start it with
`./start.sh`. The model takes 7 to 12 GB of memory while it is in use. It is
unloaded when Refill stops, or after 5 minutes without use.

| Two places held, and two people waiting | The interview room |
|---|---|
| ![The page with two places held, and the bench of 200 people as coloured squares](docs/img/places.png) | ![The interview room, with an invented resume beside the call](docs/img/room.png) |

The pictures were taken without the model, so the page says "rules only".

## Settings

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

The page is set in [Anek](https://github.com/EkType/Anek), which has English
and Hindi in one family. It is included, under the Open Font License.

By default the model runs on this machine. The voice button uses Chrome's
speech recognition, which sends the audio to Google. Typing doesn't.

## How it is tested

```bash
go test ./...                    # about a minute
./bin/refill eval                # how well the model reads labelled replies
./bin/refill compare             # against calling down the list, simulated
```

-   **It is crashed at every step.** One full request has 826 points where it could
    crash. A test crashes at each one, restarts, and checks that it ends the same way.
-   **It is crashed at random:** 60 requests, with 2,204 crashes in all.
-   **The real program is killed** with `SIGKILL`, eight times in one request.
-   **Twelve people say yes at the same moment,** to one place, with two servers on
    the same data. One of them gets it.
-   After every step of the crash tests, a check looks at what people were told: never more places
    promised than there are, and nobody invited twice.
-   The model's reading is scored on replies that were kept back while tuning. The
    results are in [docs/DESIGN.md](docs/DESIGN.md).

## What it can't do

-   **It has no logins, and runs on one computer.** Anyone who can open the page is
    the manager, and can read every chat. The server only answers this computer.
    A candidate's link has a random key, but opens only here.
-   **It doesn't send real messages.** The people, their replies and how long they
    take are all simulated.
-   **The model makes mistakes.** Code checks what it wants to do, and only the
    database gives out places, but it can still misread someone or answer badly.
-   **Without the model** it understands plain answers only, and asks again or
    leaves the rest to the manager.
-   Real use would first need consent, opt-outs and quiet hours.

How it works, and why: [docs/DESIGN.md](docs/DESIGN.md).

Built by directing an AI coding agent (Claude Code).
