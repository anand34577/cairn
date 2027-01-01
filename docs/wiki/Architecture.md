# Architecture

This page is for people who want to change the code. The [design documents](https://github.com/anand34577/cairn/tree/main/docs) go much deeper.

Cairn is one Go program and one process, with the web page built in. It stores everything in SQLite or PostgreSQL.

```mermaid
flowchart TD
  you["You: page, Telegram, email, a program"] --> ch["Channels"]
  clock["Jobs"] --> eng
  ch --> eng["Engine"]
  eng --> gate{"The Gate"}
  gate -- "asks you" --> ch
  gate -- "AI request" --> brain["Brain"]
  gate -- "action" --> hands["Hands"]
  hands --> proof["Proof"]
  proof --> eng
  eng --> store[("Store")]
```

The Gate is the part to understand first. Nothing calls an AI or touches the world without a pass from it. Only the `gate` package can create a pass, and each one is good for a single exact action. A test fails if any other package opens a network connection or starts a program.

## Life of a task

1. A message arrives and becomes a task in the database.
2. The engine builds the request, and the Gate reserves its highest possible cost.
3. The AI answers, or proposes actions.
4. For each action, the Gate allows, asks or refuses. The engine saves "starting" before it acts, so a crash never hides something that may have happened.
5. Proof looks at the evidence and gives the result a word, such as Checked or Unknown.
6. This repeats until the AI answers, or a limit is reached.

## Where things are

| Folder | What's in it |
| --- | --- |
| `cmd/cairn` | The program and its commands |
| `internal/engine` | Tasks, chats, commands, skills in use |
| `internal/gate` | What is allowed, and the budget |
| `internal/brain` | Claude and OpenAI-style models |
| `internal/hands` | Files, web, email, MCP services, commands |
| `internal/store` | The database. The only place with SQL |
| `internal/web` | The API, and the built page |
| `internal/text` | Every sentence, in English and Hindi |
| `web` | The source of the page, in React |
| `test/acceptance` | Tests of the whole program, including crashes and attacks |

## Build and test

```bash
go test ./...
```

This takes a few minutes. To change the page you also need Node 26 and Chrome:

```bash
cd web
npm install
npm run build
npm test
```

`npm run build` writes into `internal/web/page`. Commit that folder with your change, because CI compares it. [CONTRIBUTING.md](https://github.com/anand34577/cairn/blob/main/CONTRIBUTING.md) has the rest.
