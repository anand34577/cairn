# 2. Architecture

## 2.1 Overview

Cairn is one Go program running as one process. It contains the web page, stores everything in one SQLite file or, if the owner prefers, in PostgreSQL, and reads one settings file. It needs no other software.

```mermaid
flowchart TD
  you["You: web page, Telegram, email or a program"] --> ch["Channels"]
  clock["Jobs and watches"] --> eng
  ch --> eng["Engine"]
  eng --> gate{"The Gate"}
  gate -- "ask the owner" --> ch
  gate -- "model call" --> brain["Brain"]
  gate -- "action" --> hands["Hands"]
  brain --> models["AI models: cloud or local"]
  hands --> world["Files, web, services"]
  hands --> proof["Proof"]
  proof --> eng
  eng --> store[("Store: SQLite or PostgreSQL")]
  store --> web["Web page: Today, story, cost"]
```

An explorable version is in [the interactive diagram](diagrams/cairn-architecture.html).

## 2.2 Components

| Component | Its one responsibility | Must never |
| --- | --- | --- |
| `engine` | Moves a task forward one saved step at a time | Call a model or a service directly |
| `gate` | Allows, asks about or refuses each model call and action. Keeps the budget | Trust what the model or a service says about safety |
| `brain` | Talks to AI models through one interface | Hold business rules |
| `hands` | Runs built-in tools and connected services | Run without a pass from the Gate |
| `proof` | Decides the result of each action from evidence | Ask a model to judge |
| `channels` | Converts Telegram and email messages to one message form, and back | Contain task logic |
| `jobs` | Starts tasks when a job is due or a watch changes | Call a model |
| `store` | Reads and writes the database | Let other components use SQL |
| `config` | Loads, checks, saves and explains settings | Hold keys |
| `web` | Serves the API and the page | Bypass the engine or the Gate |
| `skills` | Reads, checks and writes skills in the common form | Run a program that comes with a skill |
| `plugins` | Reads, shows, installs and removes plugins | Run code from a plugin |
| `backup` | Makes, checks and restores backups | Contain keys |
| `update` | Checks, tries and installs a signed release | Install anything unsigned |
| `secrets` | Keeps keys in the system's secure store | Show a key |
| `traces` | Sends traces when an address is set | Include words unless asked |
| `text` | Holds every sentence in English and Hindi | Be bypassed by a fixed sentence |

**How the one-gate rule is enforced.** The Gate returns a *pass*: a value that only the `gate` package can create, valid for one exact action and one use. `brain` and `hands` accept work only with a pass. An automated check fails the build if any other package opens a network connection or starts a program.

## 2.3 Life of a task

```mermaid
sequenceDiagram
  participant Y as You
  participant E as Engine
  participant G as Gate
  participant M as Model
  participant S as Service
  Y->>E: Tell Ravi Tuesday works
  E->>G: May I spend up to this much?
  G-->>E: Pass, amount reserved
  E->>M: Instructions, chat, abilities
  M-->>E: Proposes: send this email
  E->>G: May I send exactly this?
  G->>Y: Yes, No, Change it
  Y-->>G: Yes
  G-->>E: Pass for this one email
  Note over E: Saves "starting"
  E->>S: Send
  S-->>E: Accepted, id 8812
  Note over E: Saves the answer
  E->>S: Is 8812 in Sent?
  S-->>E: Yes
  E->>Y: Sent. Checked.
```

One turn of the engine:

1. Load the task and its saved steps.
2. Build the model request (2.6).
3. Ask the Gate for a pass, call the model, save the reply.
4. If the model proposes actions, take each in order: Gate, save *starting*, run, collect proof, save the result.
5. If the model gives an answer, finish the task. Otherwise repeat.

Tasks in different chats run at the same time, four at once. Work of a team does not take a place of its own. Within a task, actions run one at a time and in order.

### Task states

| State | Meaning |
| --- | --- |
| `queued` | Waiting for a free place |
| `working` | A step is in progress |
| `waiting` | Needs an answer from the owner |
| `finished` | Ended, with one outcome: `done`, `partly_done`, `failed` or `stopped` |

The outcome is calculated. A task whose last word depends on an action that failed or is *Unknown* is `partly_done`, never `done`. If an action is *Not checked*, the task shows that beside its outcome.

### Action states

```mermaid
stateDiagram-v2
  [*] --> Proposed
  Proposed --> Waiting: needs a yes
  Proposed --> Starting: allowed
  Proposed --> Refused: never allowed
  Waiting --> Starting: yes
  Waiting --> Refused: no or expired
  Starting --> Done: service answered
  Starting --> Failed: service refused
  Starting --> Unknown: crash or no answer
  Unknown --> Done: checked, it happened
  Unknown --> Starting: checked, it did not
  Unknown --> AskOwner: cannot be checked
```

### Recovery after a crash

On start, the engine looks at every unfinished task:

| Saved state | What it does |
| --- | --- |
| `proposed` or `waiting` | Continues. Nothing has happened yet |
| `starting`, *Look* action | Runs it again |
| `starting`, service accepts a repeat key | Repeats with the same key, which cannot act twice |
| `starting`, result can be read back | Checks first, then continues or repeats |
| `starting`, anything else | Marks it *Unknown* and asks the owner |

## 2.4 The Gate

The Gate answers one question: *may this exact action happen now?* Its checks run in this order, and the first refusal ends the process.

| Order | Check | If it fails |
| --- | --- | --- |
| 1 | Is the ability switched on, and unchanged since it was reviewed? | Refuse |
| 2 | Is the action of the *Never* kind, or on the owner's block list? | Refuse |
| 3 | Is the place allowed? Files: chosen folders. Web: public sites that are not blocked. Services: connected ones | Refuse |
| 4 | Does it stay within step, message, time and cost limits? | Refuse and finish the task |
| 5 | Is the task marked, and does that remove this power? | Ask |
| 6 | Is the action *Careful*, without a matching standing permission? | Ask |

**Kinds of action**

| Kind | Examples | Result |
| --- | --- | --- |
| **Look** | Search, read a page, read an allowed file | Runs |
| **Undoable** | Change a file with a saved copy, create a draft | Runs, is reported, can be undone |
| **Careful** | Send, publish, share, buy, delete permanently | Asks |
| **Never** | Read keys, change Cairn's settings, reach a blocked place | Refused |

Built-in tools have a fixed kind. Abilities of connected services start as *Careful*; the owner can lower one after testing it.

**Budget.** Before a model call, the Gate reserves the most it could cost: the request size plus the largest allowed reply. After the call, the reservation is replaced by the real cost. If the program stops in between, the full reservation counts as spent. If a price is unknown, the limit on model calls per task applies instead.

**Approvals** are tied to a fingerprint of the action's name and exact inputs. A yes becomes useless if anything changes. Approvals expire after 60 minutes by default.

| Answer | Meaning |
| --- | --- |
| Yes | This one action, once |
| Yes, for this task | Offered only for searches and pages, when a marked task has read private data. The same ability then runs without asking until this task ends. Never offered for a *Careful* action |
| No | Refused. The agent is told, and may not ask for the same thing again in this task |
| Change it | Refused, with the owner's words as a new instruction |

## 2.5 Proof

| Result | Rule |
| --- | --- |
| **Checked** | Cairn looked at the real place afterwards and found the change |
| **Confirmed by the service** | The service answered with success and a reference, but it was not looked up |
| **Not checked** | The action ran, but there is no reliable evidence |
| **Did not work** | The service refused, or the check found no change |
| **Unknown** | It may or may not have happened |

| Action | How it is checked |
| --- | --- |
| Write, move or rename a file | Read it back and compare size and SHA-256 |
| Delete a file | Confirm that it is gone and the copy exists |
| Send a Telegram message | The message id returned by Telegram: *Confirmed by the service* |
| Send an email | Find the message id in the Sent folder |
| Ability of a connected service | A paired "read" ability chosen during review. Without one: *Confirmed* if a reference is returned, otherwise *Not checked* |

An answer to a question has no proof label. It lists its sources instead.

**Failures are rewritten.** Whatever text a tool returns with a failure, the model receives: `RESULT: THIS DID NOT HAPPEN.` followed by the reason. This prevents a vague error from being read as success.

**The final message has two parts.** The model writes the wording. Cairn adds the result line below it, built from saved steps. The page and chat always show that line.

## 2.6 The model request

The request is built in a fixed order, from the part that changes least to the part that changes most, so that model services can reuse earlier work at a lower price.

| Order | Part | Source label | Size |
| --- | --- | --- | --- |
| 1 | Fixed rules, `helper.md`, instructions of plugins, the agent's soul and work, the list of its skills, the person's wishes | Cairn, owner, plugin | Within 4,000 tokens together, for the parts supplied by Cairn |
| 2 | Built-in tools and the short ability list | Cairn, connections | Included above |
| 3 | Accepted memory that matches the task | Memory | Up to 1,000 tokens |
| 4 | Chat so far, or its summary | Owner, agent | Up to 60% of the model's space |
| 5 | Results from tools and outside text | Outside | The rest |

- **The opening is saved once.** Every request of a task begins with the same saved text, even after a restart or a change of settings.
- **Abilities load when needed.** Up to 10 connected abilities are included in full. Above that, the model receives names and one-line descriptions and requests the full details of those it needs.
- **Skills load when needed.** The request holds one line for each skill, up to about 1,500 tokens. The agent loads the instructions with `skill.read`. When the person begins a message with `/name`, the instructions go with that message.
- **Requests only grow.** Within a task, earlier parts are not edited. New details are added at the end. The one exception is a task that becomes too long, described below.
- **Choices for a chat** apply to every step in it and to teammates. An ability that is taken away is not in the request, and the engine refuses it if the model asks anyway.
- **Large results are stored, not pasted.** The model receives the start of the result and a way to read more.
- **Summaries of a chat** are made when it fills 70% of its room, or at once when the owner asks. The share can be set. The summary is saved and shown, and the owner can correct it or send the whole chat again. All messages stay.
- **Summaries of a task** are made when its steps no longer fit. The summary is a saved step. It replaces the earlier steps in the next request, while the last results stay whole. Proof, limits and the addresses really seen come from the saved steps, never from the summary. If no summary can be made, the task goes on as it is.
- **Thinking** is taken from the chat, then the agent, then the model's own setting. What a service shows of its thoughts is saved with the step and appears in the story.

**What an agent sees** is a page made by this same code, so it cannot differ from a real request.

## 2.7 Brain: AI models

Two adapters cover all supported models.

| Adapter | Reaches | Library |
| --- | --- | --- |
| `claude` | Anthropic's API | `anthropic-sdk-go` |
| `openai-style` | OpenAI, compatible services, and local servers such as Ollama or llama.cpp | Small client of our own |

**The model test** runs when a model is added and checks: reply, streaming, tool use, images, thinking, and space for text. The result decides what is offered. A model without tool use can chat but not act.

**When a service fails:** three tries with growing waits, then the task pauses and says so. A second model may be set as a fallback. Using a different company requires the owner's permission once.

**Prices** come from a table included in each release. The owner can correct any price in settings. Local models cost zero.

## 2.8 Hands: tools and services

### Built-in tools

| Tool | Kind | Notes |
| --- | --- | --- |
| `web.search` | Look | See below |
| `web.read` | Look | Web addresses only. Private network addresses are refused |
| `file.list`, `file.read`, `file.find` | Look | Allowed folders only |
| `file.write`, `file.move` | Undoable | Keeps a copy for undo. Moving many files is one action. Also writes Word documents and spreadsheets |
| `file.keep`, `file.give` | Undoable, Look | Keep a file from the chat, or give one to the owner |
| `file.trash` | Undoable | Moves to Cairn's trash, kept 30 days |
| `file.delete` | Careful | Permanent |
| `message.owner` | Look | Writes to the owner's own chat |
| `memory.save`, `memory.find` | Undoable, Look | Facts the agent notices become suggestions only |
| `chat.find` | Look | Finds earlier messages of this person |
| `job.add` | Careful | Creates a job after a yes |
| `team.ask` | Look | Asks another agent. Its own actions pass the Gate |
| `email.find`, `email.read` | Look | The owner's own mailbox |
| `email.draft`, `email.send` | Undoable, Careful | A sent message is looked up in the Sent folder |
| `shell.run` | Careful | Off by default. In a container without network, or on the computer after a typed phrase |
| `result.read` | Look | The rest of a long result |
| `ask.owner` | Look | Asks one question |
| `skill.read` | Look | Loads the instructions or a file of a skill |
| `skill.save` | Undoable | Writes a skill down as a suggestion. It is used only after the owner accepts it |
| `ability.details` | Look | Loads full details of an ability |

**Web search** uses the first available source:

| Source | Needs |
| --- | --- |
| Claude's own search | A Claude connection. No other key |
| Brave Search | A Brave key |
| SearXNG | The address of a SearXNG server |

Claude's search runs in a separate model call that contains only the search words, so the search passes the Gate like any other action and carries nothing else from the task.

### Connected services and plugins

Services connect through the **Model Context Protocol** (MCP), version 2026-07-28, using the official Go library. Earlier versions supported by that library also work.

| Feature | Supported |
| --- | --- |
| Tools, over HTTP or as a local program | Yes |
| Sign-in with OAuth or a key | Yes |
| Questions from the service to the owner | Yes |
| Long-running service jobs (Tasks extension) | When the Go library supports them |

Abilities are named `connection.ability`, for example `notion.create_page`, so two services cannot collide. Inputs are checked against the ability's published format.

A **plugin** is one file that brings agents, skills, recipes, instructions and connections. It contains no code for Cairn, so everything it can do passes the Gate. Its format is in [Data and interfaces](3-data-and-interfaces.md#34-agents-wishes-and-plugins).

## 2.9 Channels

All channels convert to one message form: person, chat, text, attachments, and an optional button choice.

| | Web page | Telegram |
| --- | --- | --- |
| Receives | HTTP API | Long polling, so no public address is needed |
| Live progress | Server-sent events | A temporary draft, then one final saved message |
| Approvals | Card with buttons | Message with buttons. The button carries only the approval's id |
| Files | Up to 50 MB | Up to 20 MB, Telegram's limit for bots |
| Offline | Reconnects and catches up | Telegram keeps messages for 24 hours |

**Email** can be a channel too: Cairn reads the inbox for messages from an address the owner allowed, with a secret word in the subject, and answers by email. **Voice** messages are turned into text by a service the owner chooses, which may run on the same computer, and answers can be spoken.

**Commands** such as `/status` are carried out by the engine without a model. The page and Telegram use the same code and the same words. In Telegram each chat gets its own menu, with the skills of the agent it talks to.

Outgoing messages go through an outbox table. If the program stops before a delivery is confirmed, the message may arrive twice; it is then labelled as a possible repeat.

## 2.10 Jobs and watches

- A **job** has a time rule, a request and a choice for missed runs. The next time is calculated in the owner's time zone and stored.
- When clocks change, a time that does not exist runs at the next valid minute, and a time that occurs twice runs once.
- A **watch** fetches a page or file, takes the chosen part, and compares it with the last value. Only a change starts a task.
- Jobs run without anyone present. A *Careful* action without a standing permission waits for the owner, and during quiet hours the question is held until morning.

## 2.11 Memory

Search uses the database's own index with a word splitter set to keep Hindi vowel signs inside words. A fact is included in a request when it matches the task's words, best matches first, up to 1,000 tokens. Only accepted facts are used. A fact belongs to one person, and to all agents or one.

## 2.12 Agents, people and teams

An **agent** is a saved description: name, purpose, soul, way of working, model, abilities and team. Every task belongs to one agent and one person.

| Question | Answer |
| --- | --- |
| How does an agent know who it talks to? | Each request carries that person's wishes: name, manner, length, language, and what they want or do not want |
| Can one person's data reach another? | No. Every query names the person. Chats, memory, folders, connections and history are separate |
| What does a teammate see? | Only the question it was given, its own soul and work, and the person's wishes |
| What may a teammate do? | Only what its own abilities allow. It cannot ask others in turn |
| Who pays? | The task that asked. Limits, marks and Stop cover the whole team |

| Role | May |
| --- | --- |
| **Owner** | Everything, including folders, plugins, backups, keys and updates |
| **Admin** | Manage people, AI models and settings. Cannot read others' chats |
| **Member** | Use agents, and manage their own agents, memory, jobs and connections by address |
| **Viewer** | Ask questions. Only *Look* actions are possible |

### Keeping answers honest

No model can be guaranteed never to state something false. Cairn makes it rare, and visible:

- Fixed rules tell the model to use only what it was given, to name its sources, and to say "I don't know".
- Success is never taken from the model's words. The result line comes from Proof.
- Addresses in an answer are compared with pages that were really opened. Others are named below the answer, in the same saved step, so the warning cannot be lost.
- Failures reach the model in fixed words that cannot be read as success.

## 2.13 Settings

Settings are read from built-in defaults, then `cairn.yaml`, then environment variables. The page shows which layer supplied each value.

A running task keeps the settings it started with. Changes that reduce power apply at once: stopping, lowering a limit, removing a permission, or switching off a connection.

## 2.14 Technology

| Part | Choice | Reason |
| --- | --- | --- |
| Language | Go 1.26 | One file, simple cross-building, low memory |
| Database | SQLite through `modernc.org/sqlite`, WAL mode | No installation and no C compiler |
| Optional database | PostgreSQL through `jackc/pgx` | For owners who already run one |
| MCP | `modelcontextprotocol/go-sdk` | Official |
| Telegram | Small client of our own | Eight calls are needed. Every byte passes the same checks |
| Email | `emersion/go-imap` and the standard library | Active, small |
| PDF | `ledongthuc/pdf` | Reads text without other programs |
| Key storage | `zalando/go-keyring` | Uses each system's secure store |
| Settings file | `go.yaml.in/yaml/v4` | Maintained by the YAML project. Keeps comments when saving |
| Time rules | `adhocore/gronx` | Active, small |
| Web server | Go standard library | Nothing to add |
| Web page | React, TypeScript, Vite, Tailwind, Radix | Mature accessible components |
| Charts | Hand-written SVG | Four small pictures need no library |
| Page tests | Playwright with axe | Real browsers and accessibility checks |

## 2.15 Decisions

| # | Decision | Reason | Accepted cost |
| --- | --- | --- | --- |
| D1 | One process, one SQLite file by default | Nothing to install or operate. PostgreSQL is an option with the same tests | Two databases to test |
| D2 | Store current state and an append-only history in one transaction | Fast screens and a full record | Some data is written twice |
| D3 | The Gate issues single-use passes | Makes the safe path the only path | More code in each tool |
| D4 | Proof by plain checks | In a [published study](https://arxiv.org/abs/2606.09863), model judges detected false success only slightly better than chance | More honest *Not checked* results |
| D5 | Limit power, rather than rely on detecting attacks | Attacks on this kind of assistant [succeed 40 to 75% of the time](https://arxiv.org/abs/2604.01438) in published tests | Some extra questions |
| D6 | Ask rarely | People [approve 93% of prompts](https://www.anthropic.com/engineering/claude-code-auto-mode) when asked often | Kinds and limits must be chosen with care |
| D7 | New abilities come only through MCP. Plugins package them with agents and recipes | Thousands of services exist, and no foreign code runs inside Cairn | Local MCP programs are not sandboxed |
| D8 | Text and history are stored apart | Text can be erased while the record stays valid | An extra lookup |
| D9 | Every record belongs to a person | Several people can share one Cairn, each with private data | One extra column |
| D10 | Agents are data, not code | Anyone can make one on a page, and undo a change | An agent cannot have logic of its own |
| D11 | A team works inside the task that asked | One story, one limit, one stop button | A team cannot outlive its task |
| D12 | Skills are text, in the form other assistants use | Hundreds exist, and anyone can read or write one | Programs that come with a skill do not run |

## 2.16 Growth without redesign

| Future need | Where it fits |
| --- | --- |
| Another model service | A new adapter in `brain` |
| Another chat app | A new adapter in `channels` |
| Another tool | A new entry in `hands` with a kind and a check |
| Meaning-based search | A second index beside full-text search |
