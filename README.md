<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.png">
  <img src="assets/banner.png" alt="Cairn: a personal AI assistant that asks before anything risky and shows you every step" width="100%">
</picture>

Cairn is a personal AI assistant that runs on your own computer. You talk to it in a web page or on Telegram. It reads your files, searches the web, uses the services you connect, and asks you before it sends or deletes anything.

[![Licence: MIT](https://img.shields.io/badge/licence-MIT-1f5fa8)](LICENSE)
[![Test](https://github.com/anand34577/cairn/actions/workflows/test.yml/badge.svg)](https://github.com/anand34577/cairn/actions/workflows/test.yml)
![Version 0.1.0](https://img.shields.io/badge/version-0.1.0-4d5a61)

![A chat where Cairn lists three late invoices, saves them in a spreadsheet and shows how it was done](assets/screenshot-chat.png)

## Why

An assistant that can act for you can also make mistakes for you, and most of them only tell you that a task is "done". Cairn checks. After it writes a file, it reads the file back. When it can't tell whether something happened, it says so. You can open any task later and read what the AI was sent, what it cost and which companies received data.

## What it does

- Works with Claude, with any OpenAI-style service, or with a model on your own computer through Ollama, LM Studio or llama.cpp
- Asks before careful actions, and shows exactly what will be sent and to whom
- Keeps a copy of every file it changes for 30 days, so you can undo
- Runs jobs on a schedule, or when a web page or file changes
- Lets you make several agents, each with its own character, abilities, skills and teammates
- Loads [skills](docs/wiki/Skills.md), including `SKILL.md` files written for Claude or OpenClaw
- Stops at the limits you set for a month, a day or a single task
- Gives each person in the house their own chats, memory and wishes
- Connects to MCP services, one reviewed ability at a time
- Stores everything in one SQLite file, or in your PostgreSQL

It's one program of about 27 MB with the web page inside. The page and the commands are in English and Hindi.

| Before it acts | Afterwards |
| --- | --- |
| ![A card asks whether Cairn may add a job for every Friday at 16:00](assets/screenshot-approval.png) | ![A task story with one stone for each step, its time and its cost](assets/screenshot-story.png) |

## Quick start

You need [Go 1.26](https://go.dev/dl/) or later. The web page is already built, so you don't need Node.

```bash
git clone https://github.com/anand34577/cairn.git
cd cairn
go build -trimpath -ldflags="-s -w" -o cairn ./cmd/cairn
./cairn
```

On Windows, use `-o cairn.exe` and start it with `.\cairn.exe`.

Your browser opens, signed in, and asks which AI to use, how much it may spend and what it may touch. To look around first with invented accounts and no AI, run `./cairn demo`.

The [Getting started](docs/wiki/Getting-Started.md) page walks through the first ten minutes.

## Configuration

You can change almost everything on the Settings page. The same values are in `cairn.yaml`, and each can be set by an environment variable named `CAIRN_` plus the setting. These are the ones people change first:

| Setting | What it does | Default |
| --- | --- | --- |
| `limits.month` | Most to spend in a month, in US dollars | `10` |
| `limits.task` | Most to spend on one task | `0.5` |
| `limits.approval_minutes` | How long a question waits before it counts as no | `60` |
| `safety.local_only` | Allow only AI on this computer or home network, and turn off web, phone and email | `off` |
| `block.sites` | Sites agents may never open | empty |
| `keep.text_days` | Days until the text of old tasks is deleted | `30` |
| `channels.web.listen` | Where the page answers. It has to be this computer | `127.0.0.1:8787` |

Keys never go in this file. They're kept in Windows Credential Manager, macOS Keychain or the Linux Secret Service. The [Configuration](docs/wiki/Configuration.md) page lists every setting.

## Using it without the page

```bash
./cairn run "Which invoices are still open?"   # ask, and wait for the answer
./cairn doctor                                 # check that everything works
./cairn backup ~/cairn-backup.zip              # make a backup and test it
./cairn history check                          # check that nobody changed the record
```

Programs that speak the OpenAI API can use Cairn too. Make a key under Settings, This program.

## Good to know

This is version 0.1.0. The automated tests cover crashes, prompt injection and spending limits, but they use stand-ins for Claude, Telegram and mail servers. Start with a small monthly limit and one folder.

The page only answers on the computer where Cairn runs. To reach it from elsewhere, use Telegram or an [SSH tunnel](docs/wiki/Deployment.md).

## Documentation

The [wiki](docs/wiki/Home.md) explains setup, daily use and common problems. The [design documents](docs/README.md) cover requirements, architecture, the API and the threat model.

## Contributing

Bug reports and pull requests are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) explains how to build and test. Please report security problems privately, as described in [SECURITY.md](SECURITY.md).

## Licence

[MIT](LICENSE)
