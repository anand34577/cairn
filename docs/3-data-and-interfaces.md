# 3. Data and interfaces

## 3.1 Files on disk

| Content | Windows | macOS | Linux |
| --- | --- | --- | --- |
| Settings | `%APPDATA%\Cairn\` | `~/Library/Application Support/cairn/` | `~/.config/cairn/` |
| Data | `%LOCALAPPDATA%\Cairn\` | `~/.local/share/cairn/` | `~/.local/share/cairn/` |

| File or folder | Purpose |
| --- | --- |
| `cairn.yaml` | Settings |
| `helper.md` | Instructions that every agent follows |
| `settings-history/` | Earlier versions of both |
| `cairn.db` | All data, unless PostgreSQL is used |
| `undo/` | Copies of changed files, kept 30 days |
| `backups/` | Daily backups |

`CAIRN_HOME` places everything in one folder instead.

**Settings or data?** What concerns the whole program is in the settings file: AI models, limits, privacy and channels. What belongs to one person is in the database: agents, wishes, chats, memory, folders, jobs, connections and permissions.

## 3.2 Database

Cairn uses a SQLite file by default. PostgreSQL is an option (tested with version 17) with the same tables, the same rules and the same tests. The exact definition of both is in the numbered scripts of [`internal/store/upgrades`](../internal/store/upgrades).

Times are UTC milliseconds. Money is whole millionths of a US dollar. Ids are UUIDv7 text. Every table that holds personal data has a `person_id`.

| Table | Holds |
| --- | --- |
| `people` | Name, role, language, time zone, monthly limit |
| `identities` | Signed-in browsers, linked phones and addresses, access keys, one-time codes. Only hashes of secrets |
| `agents` | Name, purpose, soul, way of working, model, thinking, abilities, team, shared or private |
| `agent_versions` | Every saved version of an agent, for undo |
| `skills`, `skill_versions` | Name, description, instructions, files, when it is used, where it came from, and every saved version |
| `skill_choices` | Which agents one person gave a skill to, or took it from |
| `profiles` | How one person wants to be treated, by all agents or by one |
| `chats`, `messages` | Conversations, with the choices made for each. Their text is in `content` |
| `content` | All erasable text and files, with their origin and an end date |
| `tasks` | One request: state, outcome, cost, limits, marks, and its parent, job or original |
| `steps` | Each model call, action and question: state, proof, rule, destination, tokens, cost, undo |
| `approvals` | Each question to the owner, its fingerprint and its answer |
| `permissions` | Standing permissions: ability, destination, job, times a day, end date |
| `folders` | Folders a person's agents may use, and whether they may change them |
| `spending` | Reserved and real cost of each model call |
| `memories` | Accepted and suggested facts, their source and any conflict |
| `jobs` | Time rule, request, watch, next run, limit |
| `connections`, `abilities` | Services, and what each may do after review |
| `plugins`, `recipes` | Installed packages, and ready-made requests |
| `outbox` | Messages that wait to be sent to Telegram or email |
| `model_tests` | What each AI model was found able to do |
| `search` | Whole-word search in Hindi and English |
| `marks` | Small values the program remembers |
| `history` | The append-only record |

**Rules**

- Each step change writes the current state and one `history` line in the same transaction.
- `history` never contains a person's words. `facts` holds only codes, ids and numbers.
- `content_fingerprint` is HMAC-SHA256 of the text, using the random key stored beside the text. Erasing the text erases the key, so the fingerprint can no longer be matched.
- `hash` is SHA-256 of the line together with `previous_hash`. The database refuses to change or delete a line.
- With SQLite there is one writer and several readers. Erased text is overwritten in the file and its log.
- A task's opening (instructions, wishes, memory, abilities) is saved once and reused, so a change in the middle of a task cannot alter what the model was told.

### PostgreSQL

`cairn database postgres` reads the address from its input, stores it in the system's secure store, copies all data, compares both sides and then changes the setting `database.key`. `cairn database sqlite` moves everything back. The earlier data is left where it was.

### History events

`ability.changed` `action.finished` `action.proposed` `action.refused` `action.starting` `action.waiting` `agent.removed` `agent.restored` `agent.saved` `approval.answered` `approval.asked` `backup.made` `backup.restored` `chat.changed` `connection.changed` `connection.removed` `content.erased` `folder.allowed` `folder.removed` `identity.linked` `identity.revoked` `job.added` `job.changed` `job.missed` `job.removed` `job.run` `memory.accepted` `memory.forgotten` `memory.suggested` `model.finished` `model.started` `permission.given` `permission.removed` `person.added` `person.changed` `person.invited` `person.removed` `plugin.changed` `plugin.installed` `plugin.removed` `profile.saved` `question.answered` `question.asked` `settings.changed` `skill.chosen` `skill.removed` `skill.restored` `skill.saved` `task.created` `task.finished`

### Erasing

| Request | Removes |
| --- | --- |
| Forget a fact | The fact, its search entry, and the stored text it came from |
| Forget a task | Its title, messages, inputs, outputs and search entries |
| Automatic, after 30 days | Expired `content` and its search entries. Titles, costs and results remain |

A task kept as a test case is not erased by age. Copies in backups disappear as backups rotate. Copies held by an AI company, Telegram or a service cannot be removed by Cairn, and it says so.

## 3.3 Settings file

```yaml
version: 1

helper:
  name: Cairn
  language: en                 # en, hi
  time_zone: Asia/Kolkata

models:
  main:  { type: claude, model: claude-sonnet-5-6, key: claude-main }
  local: { type: openai-style, url: "http://localhost:11434/v1", model: your-local-model }
use:
  tasks: main
  jobs: local
  fallback: ""

limits:
  month: 10.00
  task: 0.50

telegram: { key: telegram-bot }
block:
  sites: [example.com]
```

`key` is always the name of an entry in the system's secure store, never the key itself. Values come from built-in defaults, then this file, then environment variables such as `CAIRN_LIMITS_MONTH`.

| Setting | Meaning | Default |
| --- | --- | --- |
| `version` | The format of this file. Always 1. | `1` |
| `helper.name` | What your helper calls itself. | `Cairn` |
| `helper.language` | The language of these pages. Your helper answers in the language you write in. (`en`, `hi`) | `en` |
| `helper.time_zone` | For example Asia/Kolkata. Leave empty to use the computer's own. | empty |
| `helper.currency` | The currency of all limits and costs. (`USD`) | `USD` |
| `helper.instructions` | Where the helper's instructions are kept. | `./helper.md` |
| `limits.month` | When this is reached, nothing more is spent until next month. | `10.0` |
| `limits.day` | 0 means no limit for a day. The monthly limit always counts. | `0.0` |
| `limits.task` | A task that would cost more does not continue. | `0.5` |
| `limits.steps` | Stops a task that goes round in circles. | `40` |
| `limits.minutes` | Waiting time does not count. | `30` |
| `limits.messages` | Counts messages to other people, not answers to you. | `5` |
| `limits.approval_minutes` | After this time an unanswered question counts as no. | `60` |
| `use.tasks` | The AI model that answers you. | empty |
| `use.jobs` | A cheaper model can be enough for jobs. Empty means the same as for tasks. | empty |
| `use.short` | Used for a short first message without files. The story of each task shows which model answered. | empty |
| `use.fallback` | Used only when the first one is not answering. Your chat is then sent to this company too. | empty |
| `use.companies` | Addresses such as api.anthropic.com. Empty allows every model you add. | empty |
| `chat.tidy` | The older part of a long chat is then sent as a summary. All messages stay and can be searched. Without this, it happens only when nothing else fits. | `on` |
| `chat.tidy_at` | How much of the available space a chat may fill first. Lower costs less, higher keeps more exact words. | `70` |
| `quiet.from` | During quiet hours only answers and questions you are waiting for reach your phone. | `22:00` |
| `quiet.to` | Leave both empty for no quiet hours. | `07:00` |
| `quiet.messages_per_day` | For example results of jobs. The rest arrive the next day. | `10` |
| `block.sites` | One address per line, such as example.com. Pages below it are blocked too. | empty |
| `block.abilities` | One name per line, such as file.delete. A star stands for anything: email.* | empty |
| `safety.local_only` | Only AI on this computer or your home network works. Web, phone and email stop. | `off` |
| `safety.careful_reader` | A second AI call without abilities reads web pages first. Safer, slower, and costs more. | `off` |
| `safety.shell` | off, container (needs Docker or Podman), or computer. With computer you type a phrase before every command. (`off`, `container`, `computer`) | `off` |
| `safety.shell_image` | The system that commands run in. | `alpine:3` |
| `search.source` | auto uses Claude's search if you use Claude, or the service set below. (`auto`, `claude`, `brave`, `searxng`, `off`) | `auto` |
| `search.url` | Only for searxng, a search service you run yourself. | empty |
| `search.key` | Only for brave. | empty |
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
| `keep.text_days` | Older messages and requests are deleted. Titles, costs and results stay. | `30` |
| `keep.backups` | One is made each day. The oldest are removed. | `7` |
| `keep.disk_gb` | When it is full, extra backups and then the oldest text are deleted. Costs and results stay. | `5` |
| `traces.url` | A collector that understands OpenTelemetry. Empty means off. | empty |
| `traces.content` | Off sends only names, times and costs. | `off` |
| `updates.url` | Where new versions are announced. | empty |
| `updates.public_key` | An update without a matching signature is refused. | empty |
| `database.key` | Empty keeps the data in a file. Use the command "cairn database postgres" to move it. | empty |
| `channels.web.listen` | Where the page answers. Only this computer can open it. Changes apply at the next start. | `127.0.0.1:8787` |
| `models.<name>.type` | claude, openai-style, or practice (made-up replies, no AI). (`claude`, `openai-style`, `practice`) | empty |
| `models.<name>.model` | The exact name the service uses for the model. | empty |
| `models.<name>.url` | The web address of the service, often ending in /v1. Not needed for Claude. | empty |
| `models.<name>.key` | The name of the key in the computer's secure store. Never the key itself. | empty |
| `models.<name>.month` | 0 means only the general limit counts. | empty |
| `models.<name>.thinking` | An agent or a chat can choose differently. (`usual`, `off`, `low`, `medium`, `high`, `max`) | empty |
| `models.<name>.price.input` | Corrects the built-in price. | empty |
| `models.<name>.price.reused` | Leave out if there is no lower price for repeated text. | empty |
| `models.<name>.price.output` | Corrects the built-in price. | empty |

`database.key`, `channels.web.listen` and the update address can only be changed in the file, never from the page.

## 3.4 Agents, skills, wishes and plugins

### An agent

| Part | Meaning |
| --- | --- |
| Name, purpose | How people and other agents recognise it |
| **Soul** | Who it is and how it speaks |
| **Work** | How it works: steps, rules, knowledge |
| Model | One of the models in the settings, or the usual one |
| Thinking | `off`, `low`, `medium`, `high`, `max`, or as usual |
| Skills | Chosen on the agent or on the skill |
| Abilities | All, or a chosen list. An agent never sees an ability it was not given |
| Team | Agents it may ask for help |
| Shared | Everyone in the household may use it |

### A skill

A skill is a `SKILL.md` file, or a zip with that file and up to 20 text files beside it. It is the form used by Claude, OpenClaw and others, so skills can be exchanged in both directions.

```markdown
---
name: weekly-report
description: Writes my weekly report. Use when I ask for the report or send notes of the week.
---

1. Ask which week, if I did not say.
2. Begin with the three most important results, with numbers.
3. Keep it under one page.
```

| Part | Rule |
| --- | --- |
| `name` | Small letters, numbers and dashes, at most 40. Typed as `/weekly-report` |
| `description` | At most 1,000 characters. All the agent sees until it loads the skill |
| Instructions | At most 50,000 characters |
| `disable-model-invocation: true` | The skill is used only when the person names it |
| Files | Text only. Programs are kept as text and never run |

**Who has it.** A skill belongs to every agent or to chosen ones. A person's choice for one agent counts before the general one.

### Order of instructions

Earlier parts win over later ones.

1. Cairn's fixed rules: say only what results show, name sources, say "I don't know"
2. `helper.md`, then instructions from a plugin that is switched on
3. The agent's soul and work, then a skill that is in use
4. The person's wishes for all agents, then for this agent
5. Accepted memory, as information only

### A plugin

A plugin is one YAML file, or a zip that holds a `plugin.yaml`. *Save as a plugin* on an agent writes such a file.

```yaml
name: garden-helper
version: 1.0.0
about: Plans what to plant and when
author: Asha
instructions: Dates are for the northern half of the world.
agents:
  - name: Gardener
    about: Knows plants and seasons
    soul: Calm, practical, never in a hurry.
    work: Ask for the town first. Always name the month.
    abilities: [web.search, web.read, memory.find]
skills:
  - name: garden-year
    about: Plans a whole year for a garden. Use when the person asks for a yearly plan.
    text: Ask for the town and the size first. Then go month by month.
recipes:
  - { name: This month, ask: "What should I plant this month?" }
connections:
  - { name: weather, address: "https://mcp.example.com/mcp", sign_in: key }
```

| Rule | Reason |
| --- | --- |
| A plugin contains descriptions, never code for Cairn | It cannot go around the Gate |
| It is installed switched off, and shows everything it brings | The owner decides after reading |
| Its connections are added with every ability off | Each ability is reviewed like any other |
| Changing a plugin means installing the new file, which is off again | A later version cannot gain power silently |
| Removing it removes what it added | Nothing is left behind |

## 3.5 Commands

Everyday use needs no commands. These exist for people who want them.

| Command | Purpose |
| --- | --- |
| `cairn` | Start, and open the page |
| `cairn serve` | Start without opening a browser |
| `cairn sign-in` | Print a new one-time sign-in link |
| `cairn doctor` | Run the health check |
| `cairn run "<request>"` | Run a task and print the result |
| `cairn replay <task>` | Run a task again without real actions. `--model`, `--instructions` |
| `cairn backup [file]` / `cairn restore <file>` | Back up, restore, or move to another computer |
| `cairn history [check]` | Print the history, or check it for changes |
| `cairn database postgres` / `sqlite` | Move all data to the other database |
| `cairn update [back]` | Install a newer version, or return to the earlier one |
| `cairn demo` | Look around with invented accounts and no AI |
| `cairn config check` / `config explain <name>` | Validate the file, or describe a setting, its value and its source |
| `cairn version` | Show version and build |

`--json` gives machine-readable output. Exit codes: `0` success, `1` failed, `2` wrong use, `3` needs the owner.

| Environment variable | Purpose |
| --- | --- |
| `CAIRN_HOME` | One folder for everything |
| `CAIRN_KEY_PASSPHRASE` | Keep keys in a file encrypted with this passphrase, for computers without a secure store. At least 12 characters |
| `CAIRN_NO_BROWSER` | Do not open a browser |
| `CAIRN_<SETTING>` | Set any setting, for example `CAIRN_LIMITS_MONTH=5` |

## 3.6 Web API

JSON over HTTP under `/api/v1`. The page uses this same API. An OpenAPI description is generated from the code and served at `/api/v1/openapi.json`.

| Method and path | Purpose | Who |
| --- | --- | --- |
| `GET /abilities` | List every ability an agent can be given | Everyone signed in |
| `POST /access-keys` | Make a key for another program. It is shown once | Everyone signed in |
| `GET /agents` | List agents: your own and shared ones | Everyone signed in |
| `POST /agents` | Create an agent | Everyone signed in |
| `PATCH /agents/{id}` | Change an agent | Everyone signed in |
| `DELETE /agents/{id}` | Remove an agent. Its old tasks stay readable | Everyone signed in |
| `GET /agents/{id}/plugin` | Download an agent as a plugin that others can install | Everyone signed in |
| `GET /agents/{id}/sees` | Everything an agent is told and can do, in one chat with ?chat= | Everyone signed in |
| `POST /agents/{id}/undo` | Return an agent to its earlier version | Everyone signed in |
| `GET /approvals` | List approvals that wait for an answer | Everyone signed in |
| `POST /approvals/{id}` | Answer an approval: yes, yes_task, no or change | Everyone signed in |
| `GET /backups` | List backups | Owner |
| `POST /backups` | Make a backup now, checked by restoring it | Owner |
| `GET /backups/{name}` | Download a backup | Owner |
| `POST /backups/{name}/restore` | Return everything to a backup | Owner |
| `GET /cases` | List saved test cases | Everyone signed in |
| `POST /chat/completions` | Ask in the form that OpenAI-style programs use. Needs an access key | Everyone signed in |
| `GET /chats` | List chats | Everyone signed in |
| `POST /chats` | Start a chat | Everyone signed in |
| `PATCH /chats/{id}` | Rename or pin a chat, or choose its model, thinking and abilities | Everyone signed in |
| `DELETE /chats/{id}` | Delete every word of a chat. What was done and what it cost stays in the history | Everyone signed in |
| `GET /chats/{id}/file` | Download a chat as text | Everyone signed in |
| `GET /chats/{id}/messages` | List the messages of a chat | Everyone signed in |
| `POST /chats/{id}/messages` | Send a message. Returns the task | Everyone signed in |
| `GET /chats/{id}/state` | How full a chat is, its summary, and what was chosen for it | Everyone signed in |
| `PUT /chats/{id}/summary` | Correct the summary of a chat. An empty one sends the whole chat again | Everyone signed in |
| `POST /chats/{id}/tidy` | Sum up the chat so far, so that it takes less space | Everyone signed in |
| `GET /commands` | The commands that begin with a slash, and the skills of an agent with ?agent= | Everyone signed in |
| `POST /commands` | Carry out a command such as /status | Everyone signed in |
| `GET /computer` | Whether Cairn starts with the computer | Owner |
| `POST /computer` | Start Cairn with the computer, or not | Owner |
| `GET /connections` | List connected services and their abilities | Everyone signed in |
| `POST /connections` | Add a service by address or program | Everyone signed in |
| `GET /connections-known` | The reviewed list of recommended services | Everyone signed in |
| `POST /connections/paste` | Read settings from another AI tool. Nothing is saved until you add them | Everyone signed in |
| `PATCH /connections/{id}` | Switch a service on or off, or give it a new key | Everyone signed in |
| `DELETE /connections/{id}` | Remove a service and its keys | Everyone signed in |
| `POST /connections/{id}/abilities` | Review abilities: kind of action, on or off, and how to check it | Everyone signed in |
| `POST /connections/{id}/sign-in` | Start signing in to a service. Returns the address to open | Everyone signed in |
| `POST /connections/{id}/test` | Connect now and look at what is offered | Everyone signed in |
| `GET /events` | Live updates (server-sent events) | Everyone signed in |
| `POST /files` | Upload a file. Its name goes in the header X-File-Name, URL-encoded | Everyone signed in |
| `GET /files/{id}` | Download a file | Everyone signed in |
| `GET /folders` | List the folders your agents may use | Everyone signed in |
| `POST /folders` | Share a folder with your agents, or with another person's | Owner |
| `POST /folders/look` | List the folders inside a folder, to choose one | Owner |
| `DELETE /folders/{id}` | Stop sharing a folder | Everyone signed in |
| `GET /health` | State of every part | Anyone on this computer |
| `GET /history` | Download the whole history, one line for each event | Owner |
| `GET /history/check` | Check that no line of the history was changed | Owner |
| `GET /identities` | Where you are signed in, and linked phones | Everyone signed in |
| `DELETE /identities/{id}` | Sign out a browser, or disconnect a phone | Everyone signed in |
| `POST /import` | Bring in everything from another computer's backup file | Owner |
| `GET /jobs` | List jobs and watches | Everyone signed in |
| `POST /jobs` | Add a job | Everyone signed in |
| `POST /jobs/when` | Say a time rule in words, with the next times | Everyone signed in |
| `PATCH /jobs/{id}` | Change or pause a job | Everyone signed in |
| `DELETE /jobs/{id}` | Remove a job | Everyone signed in |
| `POST /jobs/{id}/run` | Run a job now | Everyone signed in |
| `GET /jobs/{id}/tasks` | The history of a job | Everyone signed in |
| `POST /keys` | Save the key for a setting in the secure store. An empty key deletes it | Owner |
| `POST /links` | Get a one-time code that links a phone | Everyone signed in |
| `POST /links/email` | Allow requests by email from an address, with a secret word in the subject | Everyone signed in |
| `POST /links/test` | Send a real test message to your phone | Everyone signed in |
| `POST /listen` | Turn speech into text | Everyone signed in |
| `PATCH /me` | Change your name, language or time zone | Everyone signed in |
| `GET /memories` | List what is remembered, and suggestions | Everyone signed in |
| `POST /memories` | Remember a fact | Everyone signed in |
| `PATCH /memories/{id}` | Change or accept a fact | Everyone signed in |
| `DELETE /memories/{id}` | Forget a fact and the text it came from | Everyone signed in |
| `GET /models` | List AI models | Everyone signed in |
| `GET /models-found` | Look for model servers on this computer | Everyone signed in |
| `POST /models/{name}` | Add or change an AI model | Owner, admin |
| `DELETE /models/{name}` | Remove an AI model and its key | Owner, admin |
| `POST /models/{name}/test` | Find out what a model can do | Owner, admin |
| `GET /oauth/return` | Where a service sends you back after signing in | Anyone on this computer |
| `GET /openapi.json` | This description | Anyone on this computer |
| `GET /people` | List people | Owner, admin |
| `POST /people` | Add a person | Owner, admin |
| `PATCH /people/{id}` | Change a person's role or limit | Owner, admin |
| `DELETE /people/{id}` | End a person's access at once | Owner, admin |
| `POST /people/{id}/invite` | Get a sign-in link for a person. It works once, within a day | Owner, admin |
| `GET /permissions` | List standing permissions | Everyone signed in |
| `DELETE /permissions/{id}` | End a standing permission | Everyone signed in |
| `GET /plugins` | List plugins with everything they bring | Owner |
| `POST /plugins` | Install a plugin from a plugin.yaml or zip file. It stays off until reviewed | Owner |
| `PATCH /plugins/{id}` | Switch a plugin on or off | Owner |
| `DELETE /plugins/{id}` | Remove a plugin and what it added | Owner |
| `GET /profile` | How you want to be treated by every agent, or by one with ?agent= | Everyone signed in |
| `PUT /profile` | Change how you want to be treated | Everyone signed in |
| `GET /questions` | List questions from connected services | Everyone signed in |
| `POST /questions/{id}` | Answer a connected service | Everyone signed in |
| `GET /recipes` | List ready-made requests | Everyone signed in |
| `POST /recipes` | Save a ready-made request | Everyone signed in |
| `DELETE /recipes/{id}` | Remove a ready-made request | Everyone signed in |
| `GET /search` | Find words in tasks, messages, files and memory | Everyone signed in |
| `GET /session` | Who is signed in, and the change token | Everyone signed in |
| `POST /session` | Sign in with a one-time link | Anyone on this computer |
| `DELETE /session` | Sign out | Everyone signed in |
| `GET /settings` | Read settings | Owner, admin |
| `PATCH /settings` | Change settings | Owner, admin |
| `GET /settings/schema` | JSON Schema for the settings file | Everyone signed in |
| `POST /settings/undo` | Return to the earlier settings | Owner, admin |
| `GET /skills` | List skills: your own and shared ones, without their text | Everyone signed in |
| `POST /skills` | Add a skill | Everyone signed in |
| `POST /skills/look` | Read skills from a file, a web address or a pasted text, without adding them | Everyone signed in |
| `GET /skills/ready` | Ready-made skills that come with Cairn | Everyone signed in |
| `GET /skills/{id}` | Read one skill | Everyone signed in |
| `PATCH /skills/{id}` | Change a skill, switch it on or off, or accept a suggested one | Everyone signed in |
| `DELETE /skills/{id}` | Remove a skill | Everyone signed in |
| `POST /skills/{id}/choose` | Give a skill to an agent or take it away, for yourself. An empty agent means all of them, null returns to the usual | Everyone signed in |
| `GET /skills/{id}/file` | Download a skill as a SKILL.md or zip that other programs can read | Everyone signed in |
| `POST /skills/{id}/undo` | Return a skill to its earlier version | Everyone signed in |
| `GET /spending` | Cost by day and model | Everyone signed in |
| `GET /steps/{id}/request` | The exact text sent to the model | Everyone signed in |
| `GET /steps/{id}/result` | The whole result of a step | Everyone signed in |
| `POST /steps/{id}/undo` | Undo an action | Everyone signed in |
| `GET /steps/{id}/why` | What is recorded about a step: the rule, the answer, and what had been read | Everyone signed in |
| `POST /stop-all` | Stop everything | Everyone signed in |
| `GET /tasks` | List tasks, newest first | Everyone signed in |
| `GET /tasks/{id}` | Read a task's story | Everyone signed in |
| `POST /tasks/{id}/again` | Run a task again without real actions, with other instructions or another model | Everyone signed in |
| `POST /tasks/{id}/case` | Keep a task as a test case, or stop keeping it | Everyone signed in |
| `DELETE /tasks/{id}/content` | Forget the text of a task | Everyone signed in |
| `GET /tasks/{id}/handover` | A note with what is done and what is left | Everyone signed in |
| `GET /tasks/{id}/history` | The saved history of one task | Everyone signed in |
| `POST /tasks/{id}/retry` | Try again as a new task | Everyone signed in |
| `POST /tasks/{id}/stop` | Stop one task | Everyone signed in |
| `GET /tools` | Every ability, and which of your agents has it | Everyone signed in |
| `POST /tools/{name}/block` | Switch an ability off for everyone, or on again | Owner |
| `GET /updates` | Look for a new version | Owner |
| `POST /updates` | Install the new version | Owner |

**Conventions**

- The page signs in with a cookie and sends `X-Cairn-Token` with every change. Other programs send `Authorization: Bearer <access key>`, with a key made under Settings.
- Sending a `POST` twice with the same `Idempotency-Key` header has one effect.
- `PATCH /settings` carries the version it was based on. If the file changed since, the answer is `409`.
- `GET /events` accepts `Last-Event-ID` and continues from there.
- A viewer can read, and cannot change anything.

**Asking from a script**

```bash
curl http://127.0.0.1:8787/api/v1/chat/completions \
  -H "Authorization: Bearer $CAIRN_ACCESS_KEY" -H "Content-Type: application/json" \
  -d '{"model": "cairn", "messages": [{"role": "user", "content": "What is due today?"}]}'
```

**Errors** have one form:

```json
{
  "code": "model_unavailable",
  "message": "The AI service is not answering.",
  "next": "Cairn will try again by itself. You can also stop the task.",
  "details": "HTTP 529"
}
```

## 3.7 Updates

The update address in `updates.url` answers with one JSON document:

```json
{
  "version": "1.2.0", "notes": "What is new",
  "files": { "windows-amd64": { "url": "https://…", "sha256": "…", "signature": "…" } }
}
```

The signature is Ed25519 over version, platform and SHA-256, one per line, and is checked with `updates.public_key`. Cairn then copies its data, starts the new program on that copy, and installs it only if it answers. The earlier program stays beside it for `cairn update back`. Without an address and a key, updates are off.

## 3.8 Internal interfaces

```go
// Brain: one per kind of AI service.
type Brain interface {
	Reply(ctx context.Context, pass gate.Pass, req Request, hooks Hooks) (Reply, error)
	Space(ctx context.Context) int64 // tokens the model can read, 0 if unknown
}

// Tool: every built-in tool and connected ability.
type Tool struct {
	Name, About string
	Schema      map[string]any
	Kind        string // look, undoable, careful, never

	Place       func(e *Env, in json.RawMessage) string // a refusal code, or empty
	Destination func(e *Env, in json.RawMessage) string // who receives something
	Card        func(e *Env, in json.RawMessage) []Field
	Run         func(ctx context.Context, e *Env, in json.RawMessage) (Result, error)
	Check       func(ctx context.Context, e *Env, in json.RawMessage) proof.Finding
}
```

`Run` is reached only through `Tool.Do`, which needs a `gate.Pass`. A pass can be created only inside the `gate` package, names one action fingerprint, and works once.
