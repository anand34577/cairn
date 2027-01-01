# Configuration

Most people never open a file: the Settings page covers nearly everything, and **Undo the last change** brings earlier settings back. This page is the full list.

## Three ways to change a setting

1. On the page, under **Settings** or **Connections**.
2. In `cairn.yaml`. [Installation](Installation) says where it is. Cairn notices a saved change by itself, and keeps the earlier settings if the new ones contain a mistake.
3. With an environment variable: `CAIRN_` and the name in capitals, with a line in place of each dot. `limits.month` becomes `CAIRN_LIMITS_MONTH`. This wins over the file, and the page shows the value as fixed.

Check the file after editing it:

```bash
./cairn config check
```

You should see `The settings are valid.` To find out where a value comes from:

```bash
./cairn config explain limits.month
```

```
Most to spend each month
When this is reached, nothing more is spent until next month.

Value:   10
From:    file
Default: 10
```

## An example

```yaml
version: 1

helper:
  name: Cairn
  time_zone: Europe/Lisbon

models:
  main:  { type: claude, model: claude-sonnet-5-6, key: claude-main }
  local: { type: openai-style, url: "http://localhost:11434/v1", model: qwen3:32b }

use:
  tasks: main
  jobs: local

limits:
  month: 15
  task: 0.5
```

`key` is the name of an entry in your system's secure store. It's never the key itself. Paste keys on the page, and Cairn puts them there.

None of the settings below are required. Without an AI model, though, Cairn can't answer anything.

## General

| Setting | What it does | Default |
| --- | --- | --- |
| `version` | The format of this file. Always 1. | `1` |
| `helper.name` | What your helper calls itself. | `Cairn` |
| `helper.language` | The language of these pages. Your helper answers in the language you write in. (`en`, `hi`) | `en` |
| `helper.time_zone` | For example Asia/Kolkata. Leave empty to use the computer's own. | empty |
| `helper.currency` | The currency of all limits and costs. (`USD`) | `USD` |
| `helper.instructions` | Where the helper's instructions are kept. | `./helper.md` |

## Limits

Amounts are in US dollars. When a limit is reached, the task stops and says so.

| Setting | What it does | Default |
| --- | --- | --- |
| `limits.month` | When this is reached, nothing more is spent until next month. | `10.0` |
| `limits.day` | 0 means no limit for a day. The monthly limit always counts. | `0.0` |
| `limits.task` | A task that would cost more does not continue. | `0.5` |
| `limits.steps` | Stops a task that goes round in circles. | `40` |
| `limits.minutes` | Waiting time does not count. | `30` |
| `limits.messages` | Counts messages to other people, not answers to you. | `5` |
| `limits.approval_minutes` | After this time an unanswered question counts as no. | `60` |

## Which AI answers

Each value is the name of a model from the next table, such as `main`.

| Setting | What it does | Default |
| --- | --- | --- |
| `use.tasks` | The AI model that answers you. | empty |
| `use.jobs` | A cheaper model can be enough for jobs. Empty means the same as for tasks. | empty |
| `use.short` | Used for a short first message without files. The story of each task shows which model answered. | empty |
| `use.fallback` | Used only when the first one is not answering. Your chat is then sent to this company too. | empty |
| `use.companies` | Addresses such as api.anthropic.com. Empty allows every model you add. | empty |

## AI models

Put your own name in place of `<name>`. Cairn knows the prices of common Claude models. For others, enter a price, or costs can't be counted.

| Setting | What it does | Default |
| --- | --- | --- |
| `models.<name>.type` | claude, openai-style, or practice (made-up replies, no AI). (`claude`, `openai-style`, `practice`) | empty |
| `models.<name>.model` | The exact name the service uses for the model. | empty |
| `models.<name>.url` | The web address of the service, often ending in /v1. Not needed for Claude. | empty |
| `models.<name>.key` | The name of the key in the computer's secure store. Never the key itself. | empty |
| `models.<name>.month` | 0 means only the general limit counts. | empty |
| `models.<name>.thinking` | An agent or a chat can choose differently. (`usual`, `off`, `low`, `medium`, `high`, `max`) | empty |
| `models.<name>.price.input` | Corrects the built-in price. | empty |
| `models.<name>.price.reused` | Leave out if there is no lower price for repeated text. | empty |
| `models.<name>.price.output` | Corrects the built-in price. | empty |

## Long chats

| Setting | What it does | Default |
| --- | --- | --- |
| `chat.tidy` | The older part of a long chat is then sent as a summary. All messages stay and can be searched. Without this, it happens only when nothing else fits. | `on` |
| `chat.tidy_at` | How much of the available space a chat may fill first. Lower costs less, higher keeps more exact words. | `70` |

## Quiet hours

| Setting | What it does | Default |
| --- | --- | --- |
| `quiet.from` | During quiet hours only answers and questions you are waiting for reach your phone. | `22:00` |
| `quiet.to` | Leave both empty for no quiet hours. | `07:00` |
| `quiet.messages_per_day` | For example results of jobs. The rest arrive the next day. | `10` |

## Blocking and safety

`safety.shell` lets agents run commands. Leave it off unless you need it. `container` keeps commands away from your files, and `computer` runs them with your rights.

| Setting | What it does | Default |
| --- | --- | --- |
| `block.sites` | One address per line, such as example.com. Pages below it are blocked too. | empty |
| `block.abilities` | One name per line, such as file.delete. A star stands for anything: email.* | empty |
| `safety.local_only` | Only AI on this computer or your home network works. Web, phone and email stop. | `off` |
| `safety.careful_reader` | A second AI call without abilities reads web pages first. Safer, slower, and costs more. | `off` |
| `safety.shell` | off, container (needs Docker or Podman), or computer. With computer you type a phrase before every command. (`off`, `container`, `computer`) | `off` |
| `safety.shell_image` | The system that commands run in. | `alpine:3` |

## Web search

| Setting | What it does | Default |
| --- | --- | --- |
| `search.source` | auto uses Claude's search if you use Claude, or the service set below. (`auto`, `claude`, `brave`, `searxng`, `off`) | `auto` |
| `search.url` | Only for searxng, a search service you run yourself. | empty |
| `search.key` | Only for brave. | empty |

## Telegram, email and voice

| Setting | What it does | Default |
| --- | --- | --- |
| `telegram.key` | In Telegram, write /newbot to @BotFather. It answers with the key. | empty |
| `email.address` | Your agents read and write with this account. | empty |
| `email.read_server` | For example imap.example.com | empty |
| `email.send_server` | For example smtp.example.com | empty |
| `email.key` | Many services need an app password made for this purpose. | empty |
| `voice.url` | Any service with OpenAI-style audio, often ending in /v1. Can run on this computer. | empty |
| `voice.key` | Only if the service asks for one. | empty |
| `voice.listen_model` | Turns your voice messages into text. | `whisper-1` |
| `voice.speak_model` | Empty means answers are only written. | empty |
| `voice.voice` | A name the service knows. | `alloy` |

## Keeping data

| Setting | What it does | Default |
| --- | --- | --- |
| `keep.text_days` | Older messages and requests are deleted. Titles, costs and results stay. | `30` |
| `keep.backups` | One is made each day. The oldest are removed. | `7` |
| `keep.disk_gb` | When it is full, extra backups and then the oldest text are deleted. Costs and results stay. | `5` |

## The program itself

`database.key`, `channels.web.listen` and the update address can only be changed in the file, never from the page.

| Setting | What it does | Default |
| --- | --- | --- |
| `traces.url` | A collector that understands OpenTelemetry. Empty means off. | empty |
| `traces.content` | Off sends only names, times and costs. | `off` |
| `updates.url` | Where new versions are announced. | empty |
| `updates.public_key` | An update without a matching signature is refused. | empty |
| `database.key` | Empty keeps the data in a file. Use the command "cairn database postgres" to move it. | empty |
| `channels.web.listen` | Where the page answers. Only this computer can open it. Changes apply at the next start. | `127.0.0.1:8787` |

## Environment variables

| Variable | What it does | Example |
| --- | --- | --- |
| `CAIRN_HOME` | Keeps settings and data in one folder | `/srv/cairn` |
| `CAIRN_KEY_PASSPHRASE` | Keeps keys in an encrypted file, for computers without a secure store. At least 12 characters | a long phrase |
| `CAIRN_NO_BROWSER` | Starts without opening a browser | `1` |
| `CAIRN_<SETTING>` | Sets any setting above | `CAIRN_LIMITS_MONTH=5` |

Cairn doesn't read a `.env` file by itself. `.env.example` is for `docker run --env-file`, as shown in [Deployment](Deployment).

## Instructions for every agent

`helper.md`, beside `cairn.yaml`, holds plain text that all agents follow. Use it for rules that concern everyone, such as "Prices are in euros unless I say otherwise."
