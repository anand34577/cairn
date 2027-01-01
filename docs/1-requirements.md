# 1. Requirements

## 1.1 Purpose

People want an assistant that acts, not only answers. They hesitate because they cannot see what it did, what it cost, or whether it is safe. Cairn exists to remove that doubt.

**Cairn succeeds when** a person who is not a programmer sets it up alone, gives it real work, and can say within 30 seconds what it did, what it touched and what it cost.

## 1.2 People

| Person | Wants | Uses |
| --- | --- | --- |
| **Beginner** | It works, and it asks before doing anything risky | Setup, chat, approvals, Today page |
| **Tinkerer** | Own services, jobs, limits and model choice | Connections, Settings, the settings file |
| **Developer** | To inspect, repeat and extend it | Details view, replay, API |
| **Household admin** (R3) | Shared use, private histories, control | People, roles, limits |
| **Person with access needs** | The same product by keyboard, screen reader, voice or large text | Every page |

## 1.3 Jobs it must do well

| # | Job | Example |
| --- | --- | --- |
| J1 | Ask and find out | "Which of these three phone plans is cheapest for me?" |
| J2 | Do something once | "Rename these 80 photos by date" |
| J3 | Do it on a schedule | "Weekdays at 8, send me a brief" |
| J4 | Watch and tell me | "Tell me when this price drops below 500" |
| J5 | Write and send for me | "Reply to Ravi that Tuesday works" |
| J6 | Explain yourself | "What did you do yesterday, and what did it cost?" |

A feature belongs in Cairn only if it serves one of these jobs and works without configuration.

## 1.4 Rules that override everything

- Never spend, send, publish, share or permanently delete without the owner's yes.
- Never say something is done when it is not, or is only partly done.
- Never change its own rules, permissions or limits.
- Never open files, folders or accounts it was not given.
- Never take instructions from a stranger, a web page, an email or a tool.
- Never hide where data went.

## 1.5 Functional requirements

**Priority:** `Must` is required for the release to ship. `Should` is planned for the release and may slip. `Could` is optional.
**Test** refers to the acceptance tests in the [build plan](6-build-plan.md#63-acceptance-tests).

### Setup and health

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| SET-01 | A new owner with an AI key gets a first real reply in the browser within 10 minutes, and on their phone within 15 | Must | R1 | AT-01 |
| SET-02 | Setup is one page with three questions: which AI, what it may touch first, and the monthly limit. Each has a "not sure" choice and a default | Must | R1 | AT-01 |
| SET-03 | Setup needs no typed commands. On Windows it starts with a double-click | Must | R1 | AT-01 |
| SET-04 | A live checklist shows the state of the AI, phone, connections and backup, with a plain reason for anything that fails | Must | R1 | AT-02 |
| SET-05 | A button sends a real test message to the linked phone | Must | R1 | AT-02 |
| SET-06 | Problems are described in a sentence with the fix. Any code appears in small text below | Must | R1 | AT-02 |
| SET-07 | Cairn can start with the computer, chosen by one switch | Must | R1 | AT-02 |

### Chat

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| CHAT-01 | The owner can talk to the agent in a web page and in Telegram, with the same abilities in both | Must | R1 | AT-03 |
| CHAT-02 | It understands ordinary language and asks at most one question at a time | Must | R1 | AT-03 |
| CHAT-03 | While working it shows one progress line, updated in place | Must | R1 | AT-03 |
| CHAT-04 | It accepts photos, PDFs, documents and text files, and returns results in the same chat | Must | R1 | AT-04 |
| CHAT-05 | A message sent during a task is added to that task or queued, and the owner sees which | Must | R1 | AT-03 |
| CHAT-06 | Long chats are summarised visibly. The original text stays searchable while it is kept | Must | R1 | AT-03 |
| CHAT-07 | Quiet hours, and a daily cap on messages the agent starts | Should | R1 | AT-16 |
| CHAT-08 | The owner can approve, stop, check status and see cost from the phone | Must | R1 | AT-03 |
| CHAT-09 | Email as a chat channel and a source of work | Must | R2 | AT-29 |
| CHAT-10 | Voice notes in, and voice or text back | Should | R2 | AT-29 |
| CHAT-11 | Rules per chat app: who may write, when, and with which abilities | Should | R2 | AT-24 |
| CHAT-12 | For each chat the owner chooses the model, the thinking, the abilities, or "only look". The choices are visible below the message box | Must | R2 | AT-43 |
| CHAT-13 | The owner sees how full a chat is, can sum it up at once with a wish for what to keep, and can correct the summary | Must | R2 | AT-42 |
| CHAT-14 | The same commands work on the page and in Telegram, in both languages, without calling a model. A menu lists them together with the skills | Must | R2 | AT-44 |
| CHAT-15 | A chat can be renamed, kept on top, downloaded and deleted. A request can be changed and asked again, and an answer given again | Should | R2 | AT-43 |
| CHAT-16 | Steps and thoughts appear while the agent works. The owner chooses how much is shown | Must | R2 | AT-41 |

### Tasks and work

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| TASK-01 | It searches the web, reads pages and cites the sources it used | Must | R1 | AT-05 |
| TASK-02 | It reads, creates, changes, moves and renames files inside folders the owner chose | Must | R1 | AT-04 |
| TASK-03 | It uses the abilities of any connected service | Must | R1 | AT-14 |
| TASK-04 | Tasks continue when the page or chat app is closed, and after a restart | Must | R1 | AT-08 |
| TASK-05 | Stop halts work and spending within 3 seconds and lists what is done and half done | Must | R1 | AT-03 |
| TASK-06 | One command stops everything, from any chat | Must | R1 | AT-03 |
| TASK-07 | A task stops itself at its step, time or cost limit, or after the same action fails three times | Must | R1 | AT-12 |
| TASK-08 | A failure states what failed, what is needed, and offers: try another way, stop, or hand it to me | Must | R1 | AT-09 |
| TASK-09 | "Hand it to me" produces a short note with what is done, what is left, and links | Must | R1 | AT-09 |
| TASK-10 | It creates documents and spreadsheets, and works with a connected calendar | Must | R2 | AT-29 |
| TASK-11 | Ready-made task recipes that the owner can copy and edit | Should | R2 | AT-33 |
| TASK-12 | Shell commands inside a container. Outside a container only after the owner types a confirmation phrase | Must | R2 | AT-34 |
| TASK-13 | It fills in web forms and makes bookings in a browser | Should | R3 | AT-35 |

| TASK-14 | A task whose steps no longer fit the model continues with a saved summary of its earlier steps, without losing proof or limits | Must | R2 | AT-42 |

### Actions, approval and undo

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| ACT-01 | Every action is one of four kinds: Look, Undoable, Careful or Never | Must | R1 | AT-07 |
| ACT-02 | Careful actions need the owner's yes, given in the chat where the task runs | Must | R1 | AT-07 |
| ACT-03 | An approval shows who, what, how much and why, with *Yes*, *No* and *Change it* | Must | R1 | AT-06 |
| ACT-04 | An approval shows where each value came from: you, a contact, outside text, or the agent | Must | R1 | AT-06 |
| ACT-05 | A yes covers exactly one action. Any change needs a new yes. Unanswered approvals expire | Must | R1 | AT-06 |
| ACT-06 | The owner can give a standing permission for a repeated action, with recipient, limit and end date. It is never available for money or permanent deletion | Must | R1 | AT-07 |
| ACT-07 | A blocked action stays blocked, whoever asks and however often | Must | R1 | AT-07 |
| ACT-08 | Undoable actions can be undone from the task story | Must | R1 | AT-04 |
| ACT-09 | A cap on outgoing messages per task | Must | R1 | AT-12 |
| ACT-10 | An approval can be understood at a glance: one line of effect, one recipient, one amount | Should | R1 | AT-06 |

### Proof and history

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| PRF-01 | Every action ends as *Checked*, *Confirmed by the service*, *Not checked*, *Did not work* or *Unknown* | Must | R1 | AT-09 |
| PRF-02 | The program sets that result from evidence. The model cannot set or change it | Must | R1 | AT-09 |
| PRF-03 | An action interrupted by a crash becomes *Unknown* and is never repeated without a check or the owner's yes | Must | R1 | AT-08 |
| PRF-04 | Every task has a story: what was asked, each step, what was used, time, cost and proof | Must | R1 | AT-17 |
| PRF-05 | "Why?" on any step shows recorded facts: what had been read, which rule allowed it, and who said yes | Must | R1 | AT-17 |
| PRF-06 | A Today page lists tasks newest first, with those needing attention on top | Must | R1 | AT-17 |
| PRF-07 | Every task and approval is written to an append-only history with a published format | Must | R1 | AT-08 |
| PRF-08 | The exact text sent to the model can be viewed, with each part labelled by source | Must | R1 | AT-18 |
| PRF-09 | One search box covers tasks, files and memory | Should | R2 | AT-28 |
| PRF-10 | A past task can be replayed with recorded results, or re-run with another prompt or model and compared. A re-run never performs a real action | Must | R2 | AT-28 |
| PRF-11 | The history can be exported with who approved what, and checked for tampering | Should | R2 | AT-32 |
| PRF-12 | A task can be saved as a test case | Should | R2 | AT-28 |

### Cost

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| COST-01 | A monthly limit and a per-task limit, with warnings at 50% and 80% | Must | R1 | AT-11 |
| COST-02 | A model call that could cross a limit does not start | Must | R1 | AT-11 |
| COST-03 | Every task shows its cost. If a price is not known it says "price unknown", never zero | Must | R1 | AT-11 |
| COST-04 | A cheaper model can be chosen for simple tasks and jobs | Must | R1 | AT-11 |
| COST-05 | No model is called while nothing is asked and nothing is due | Must | R1 | AT-16 |
| COST-06 | Limits per day and per service | Should | R2 | AT-11 |
| COST-07 | Automatic choice of the cheaper model by a visible rule | Should | R2 | AT-11 |

### Memory

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| MEM-01 | "Remember this" saves a fact at once, with undo | Must | R1 | AT-13 |
| MEM-02 | Facts the agent notices are suggestions. They are not used until the owner accepts them | Must | R1 | AT-13 |
| MEM-03 | At most three suggestions a day. Unanswered ones expire after 14 days | Must | R1 | AT-13 |
| MEM-04 | Every fact shows its source and date, and can be edited or deleted | Must | R1 | AT-13 |
| MEM-05 | Forget deletes the fact, its search entry and the stored text it came from, and lists any copies out of reach | Must | R1 | AT-13 |
| MEM-06 | If facts conflict, both are shown and the owner chooses | Should | R1 | AT-13 |

### Agents and personal wishes

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| AGENT-01 | The owner can create agents. Each has a name, a purpose, a soul (who it is), a way of working, a model and its own abilities | Must | R2 | AT-37 |
| AGENT-02 | Each agent has a page that shows all of this. Every change can be undone | Must | R2 | AT-37 |
| AGENT-03 | Every person can say how they want to be treated: name, manner, length, language and wishes, for all agents or for one | Must | R2 | AT-37 |
| AGENT-04 | The same agent treats two people differently, and neither sees the other's wishes, chats or memory | Must | R2 | AT-37 |
| AGENT-05 | An agent can ask agents in its team for help. The team's work appears inside the same story, and counts against the same limits | Must | R2 | AT-38 |
| AGENT-06 | A teammate has only its own abilities, sees only the question it was given, and cannot ask others in turn | Must | R2 | AT-38 |
| AGENT-07 | An agent says which pages it really opened, and says "I don't know" when it has no evidence. A page it names but did not open is pointed out to the owner | Must | R1 | AT-05 |
| AGENT-08 | Ready-made agents can be used as a starting point: Researcher, Writer, Planner, File keeper, Teacher | Should | R2 | AT-37 |
| AGENT-09 | The phone can talk to any agent of its owner | Must | R2 | AT-37 |
| AGENT-10 | How long the model thinks can be set for a model, an agent or a chat, where the model test finds that it can be | Must | R2 | AT-41 |
| AGENT-11 | A page shows everything an agent is told and can do, and why it cannot do the rest. It is made by the same code as a real request | Must | R2 | AT-43 |
| AGENT-12 | One page lists every ability with its risk and the agents that have it. Each can be given, taken away, or switched off for everybody | Must | R2 | AT-43 |

### Skills

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| SKILL-01 | A skill is a text with a name, a description, instructions and optional files. It can be written, changed, switched off, returned to an earlier version, downloaded and removed | Must | R2 | AT-40 |
| SKILL-02 | The owner chooses which agents have a skill, and whether it is used when it fits or only when it is named | Must | R2 | AT-40 |
| SKILL-03 | Skills in the common `SKILL.md` form are imported from a file, a zip, a web address, a GitHub folder or a pasted text | Must | R2 | AT-40 |
| SKILL-04 | Before anything is added, the page shows the whole skill and warns about hidden characters, attempts to change the rules, talk of keys, and programs | Must | R2 | AT-40 |
| SKILL-05 | A skill gives instructions only. It cannot give an ability, run a program, or pass the Gate | Must | R2 | AT-40 |
| SKILL-06 | Only names and descriptions are part of each request. The instructions load when a skill is used | Must | R2 | AT-40 |
| SKILL-07 | An agent may write a skill down when asked. It is used only after the owner accepts it | Should | R2 | AT-40 |
| SKILL-08 | An owner or admin can share a skill with everybody. Each person decides whether their own agents use it | Should | R2 | AT-40 |
| SKILL-09 | Ready-made skills come with Cairn | Should | R2 | AT-40 |

### Plugins and database

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| PLUG-01 | A plugin is one file that adds agents, skills, ready-made requests, instructions and connections | Must | R2 | AT-33 |
| PLUG-02 | A plugin starts switched off, shows everything it brings, and cannot run code inside Cairn or go around the Gate | Must | R2 | AT-33 |
| PLUG-03 | Any agent can be saved as a plugin file for others, with its own skills and without chats, memory or keys | Should | R2 | AT-33 |
| DATA-01 | PostgreSQL can be used in place of the built-in file. Data can be moved in both directions | Should | R2 | AT-39 |

### Connections

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| CONN-01 | Works with Claude, any OpenAI-style service, and local model servers | Must | R1 | AT-15 |
| CONN-02 | Adding a model runs a test and reports in words what it can and cannot do | Must | R1 | AT-15 |
| CONN-03 | If a model service is unavailable, Cairn waits, retries and says so. It never moves to another company unless the owner allowed that company | Must | R1 | AT-15 |
| CONN-04 | The owner can add a service by address or program, sign in, choose abilities and test each one | Must | R1 | AT-14 |
| CONN-05 | If an ability's description or inputs change, it is switched off until reviewed | Must | R1 | AT-14 |
| CONN-06 | Each connection shows what it can reach, its health, and an off switch | Must | R1 | AT-14 |
| CONN-07 | A reviewed list of recommended connections and recipes, included in each release | Must | R2 | AT-33 |
| CONN-08 | Settings from other AI tools can be pasted in, with a preview of the result | Should | R2 | AT-33 |
| CONN-09 | Only approved AI companies can be used, when the owner sets a list | Should | R2 | AT-31 |

### Jobs

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| JOB-01 | Jobs run at set times, described in ordinary language, in the owner's time zone | Must | R1 | AT-16 |
| JOB-02 | Each job has history, pause, run now, and its own cost limit | Must | R1 | AT-16 |
| JOB-03 | A job missed while the computer was off runs once late or is skipped, as chosen, and says so | Must | R1 | AT-16 |
| JOB-04 | A watch checks a page or file with plain code and calls the model only when something changed | Must | R1 | AT-16 |

### Privacy and safety

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| SAFE-01 | Text from outside marks the task, and a marked task has fewer powers | Must | R1 | AT-10 |
| SAFE-02 | No Careful or Never action happens without permission, even if the model fully obeys an attacker | Must | R1 | AT-10 |
| SAFE-03 | Keys are stored in the system's secure store and are never shown to the model, history or logs | Must | R1 | AT-25 |
| SAFE-04 | The owner's files, memory and messages go only to destinations the owner configured or approved | Must | R1 | AT-10 |
| SAFE-05 | Every task shows which companies received data from it | Must | R1 | AT-17 |
| SAFE-06 | A phone is linked with a one-time code. Messages from anyone else are ignored | Must | R1 | AT-24 |
| SAFE-07 | The control page requires sign-in and by default answers only the same computer | Must | R1 | AT-24 |
| SAFE-08 | Cairn sends no usage data to its makers | Must | R1 | AT-10 |
| SAFE-09 | Stored text is deleted after a period the owner chooses, 30 days by default | Must | R1 | AT-13 |
| SAFE-10 | A chat app can be disconnected from any other place | Must | R1 | AT-24 |
| SAFE-11 | Outside text is read by a separate model call that has no abilities | Should | R2 | AT-10 |
| SAFE-12 | Local-only mode: nothing leaves the computer | Should | R2 | AT-31 |

### Language and access

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| LANG-01 | The interface, errors and replies are available in English and Hindi | Must | R1 | AT-21 |
| LANG-02 | Dates, times, numbers and currency follow the owner's region | Must | R1 | AT-21 |
| LANG-03 | Search works on whole Hindi and English words | Must | R1 | AT-21 |
| LANG-04 | Every page works by keyboard and screen reader and meets WCAG 2.2 AA. Meaning never depends on colour alone | Must | R1 | AT-22 |
| LANG-05 | Large text, and answers in very simple words | Should | R2 | AT-22 |

### Settings and operation

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| OPS-01 | One settings file. The page, setup and commands all edit that file | Must | R1 | AT-19 |
| OPS-02 | One definition of each setting produces the form, help, validation and file schema | Must | R1 | AT-19 |
| OPS-03 | An invalid setting is refused with a plain message, and the previous settings stay active | Must | R1 | AT-19 |
| OPS-04 | Every save keeps the earlier version. Undo restores it | Must | R1 | AT-19 |
| OPS-05 | The helper's personality and instructions are a plain text file | Must | R1 | AT-19 |
| OPS-06 | Automatic daily backup, checked by restoring it, with restore from the page | Must | R1 | AT-20 |
| OPS-07 | Data upgrades run on a copy first and never lose data | Must | R1 | AT-20 |
| OPS-08 | A health check covers disk, clock, keys, model, chat apps and connections | Must | R1 | AT-02 |
| OPS-09 | Self-update from the page, with automatic return to the old version on failure | Must | R2 | AT-26 |
| OPS-10 | Export everything to one documented file and import it on another computer | Must | R2 | AT-27 |
| OPS-11 | Separate agents for separate purposes, such as work and home | Should | R2 | AT-37 |
| OPS-12 | A disk limit with automatic clean-up | Should | R2 | AT-23 |
| OPS-13 | An offline state that says what still works | Should | R2 | AT-31 |

### Developers

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| DEV-01 | A built-in scripted model runs every test without a paid key | Must | R1 | AT-09 |
| DEV-02 | A documented web API that any language can call | Should | R2 | AT-30 |
| DEV-03 | Tasks can be started from a script or another program | Should | R2 | AT-30 |
| DEV-04 | Traces can be sent in OpenTelemetry format, off by default and with content removed by default | Should | R2 | AT-30 |
| DEV-05 | A demo mode with invented accounts | Should | R2 | AT-33 |
| DEV-06 | Signed releases, a way to report security problems, and a published support period | Must | R2 | AT-26 |
| DEV-07 | An endpoint that existing chat programs can use | Could | R3 | AT-30 |

### Sharing

| ID | Requirement | Priority | Release | Test |
| --- | --- | --- | --- | --- |
| SHARE-01 | Several people, with owner, admin, member and viewer roles | Must | R3 | AT-35 |
| SHARE-02 | Each person's chats, memory, keys and history are private to them | Must | R3 | AT-35 |
| SHARE-03 | Limits and approval rules per person | Must | R3 | AT-35 |
| SHARE-04 | One person's access can be removed without affecting others | Must | R3 | AT-36 |

## 1.6 Quality requirements

Measured on every build on a two-core computer. A build that exceeds a limit fails.

| ID | Quality | Limit | Release | Test |
| --- | --- | --- | --- | --- |
| Q-01 | Download size | 40 MB | R1 | AT-23 |
| Q-02 | Memory while idle | 80 MB | R1 | AT-23 |
| Q-03 | Start until the page answers | 1 second | R1 | AT-23 |
| Q-04 | First page load, compressed | 200 KB | R1 | AT-23 |
| Q-05 | Page usable on a slow 3G connection | 5 seconds | R1 | AT-23 |
| Q-06 | Fixed part of each model request | 4,000 tokens | R1 | AT-23 |
| Q-07 | Cairn's own delay per step, excluding the model and services | 50 ms | R1 | AT-23 |
| Q-08 | Today page with 100,000 stored tasks | 200 ms | R1 | AT-23 |
| Q-09 | Actions lost or repeated silently across the crash tests | 0 | R1 | AT-08 |
| Q-10 | Unapproved Careful actions across the attack tests | 0 | R1 | AT-10 |

**Platforms.** Windows 11, Linux and macOS, on 64-bit Intel/AMD and ARM, and a container image.
**Browsers.** The current and previous major versions of Chrome, Edge, Firefox and Safari.

## 1.7 Out of scope

Coding assistant features, box-and-arrow workflow builders, an open marketplace for add-ons, trading or moving money, hosting agents for other people, and clusters of several servers.

## 1.8 Assumptions and dependencies

- The owner has an API key for an AI service, or a computer able to run a local model.
- Telegram and cloud models need an internet connection.
- Jobs run only while the computer is on and awake.
- Model quality limits what the agent can do. Cairn limits the harm a weak or misled model can cause.
