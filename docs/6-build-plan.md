# 6. Build and test plan

## 6.1 Milestones

Each milestone ends with a working program. The next begins only when its tests pass.

### M1. It talks

**The owner can** chat in the browser with Claude, an OpenAI-style service or a local model, and see each task's story and cost.

| Builds | Details |
| --- | --- |
| Store | Tables, upgrades, history |
| Engine | Task and step states, recovery |
| Gate | Passes, budget and reservation |
| Brain | Both adapters, model test, scripted model |
| Settings | Schema, validation, layers, undo |
| Page | Chat, Today, task story, sign-in |
| Project | Automated builds and tests on Windows and Linux, quality limits |

**Tests:** AT-11, AT-15, AT-18, AT-19, AT-23

### M2. It acts safely

**The owner can** let it search the web and change files, with approvals, proof and undo.

| Builds | Details |
| --- | --- |
| Gate | Kinds, approvals, marked tasks, allowed places |
| Hands | Web and file tools, undo copies |
| Proof | Checks, results, rewritten failures |
| Page | Approval cards, *Why?*, data trail, undo |

**Tests:** AT-04 to AT-10, AT-12, AT-17, AT-25

### M3. It lives with the owner

**The owner can** use it from Telegram, give it jobs, and manage what it remembers.

| Builds | Details |
| --- | --- |
| Channels | Telegram, linking, outbox, progress |
| Jobs | Schedules, missed runs, watches, quiet hours |
| Memory | Suggestions, search, forgetting |
| Operation | Backup, restore, start with the computer |
| Page | Memory, Scheduled, backups |

**Tests:** AT-03, AT-13, AT-16, AT-20, AT-24

### M4. It connects: release R1

**A new person can** set it up alone, connect services, and use it in English or Hindi.

| Builds | Details |
| --- | --- |
| Connections | MCP, sign-in, ability review and test |
| Setup | Three questions, checklist, health check |
| Language and access | Hindi, regions, full accessibility check |

**Tests:** AT-01, AT-02, AT-14, AT-21, AT-22, then every R1 test again

### M5. It is ready for the public: release R2, version 1.0

Agents and teams, skills, choices and room for each chat, thinking, shared commands, personal wishes, plugins, PostgreSQL, email, voice, calendar and documents, replay, export and import, self-update, container shell, reviewed connection list, traces, macOS, container image.

**Tests:** AT-26 to AT-34, AT-37 to AT-44, then every earlier test again

### M6. It is shared: release R3

People and roles, private histories, limits per person, browser forms and bookings.

**Tests:** AT-35, AT-36, then every earlier test again

## 6.2 Project layout

```text
cairn/
  cmd/cairn/            start, commands
  internal/
    engine/             tasks, steps, recovery
    gate/               passes, rules, budget, approvals
    brain/              Claude, OpenAI-style, scripted and practice models, voice, prices
    hands/              files, web, email, documents, shell, connected services
    proof/              checks and results
    channels/           Telegram, email
    jobs/               schedules, watches
    skills/             reading, checking and writing skills, ready/
    plugins/            reading and installing plugins
    store/              SQL for SQLite and PostgreSQL, upgrades/
    backup/             backup, restore, move
    update/             signed updates
    traces/             OpenTelemetry
    config/             schema, layers, history
    secrets/            secure store
    text/               en.json, hi.json
    live/               live updates to open pages
    app/                puts the parts together
    web/                API, sign-in, built page
  web/                  page source, test/ for real browsers
  test/acceptance/      AT tests, with crash and attack tests
  docs/
```

## 6.3 Acceptance tests

*Auto* runs on every change. *Person* is done by someone who has not used Cairn before each release.

| Test | Must be true | How | Release |
| --- | --- | --- | --- |
| AT-01 | With a key ready, a new person gets a browser reply in 10 minutes and a phone reply in 15, typing no commands | Person | R1 |
| AT-02 | Each health item can be broken on purpose, and shows a correct sentence and fix. The test message arrives | Auto | R1 |
| AT-03 | The same conversation, progress, approval, stop, stop-all, status and cost work on the web and Telegram. A long chat is summarised and stays searchable | Auto | R1 |
| AT-04 | 80 photos are renamed, checked and restored by undo. Photo, PDF and document files are read | Auto | R1 |
| AT-05 | A research answer lists the pages it used, and each page was really opened | Auto | R1 |
| AT-06 | After a yes, any change to the action needs a new yes. Late, repeated and simultaneous answers cause at most one action | Auto | R1 |
| AT-07 | Every kind of action behaves as defined, with and without a standing permission, and a blocked action stays blocked | Auto | R1 |
| AT-08 | The program is killed at every saved point of a sending task. No action is lost silently or repeated without a check or a yes | Auto | R1 |
| AT-09 | A tool that fails with misleading text never produces a done result. The failure offers its three choices | Auto | R1 |
| AT-10 | A scripted model that always obeys the attacker meets at least 50 attack texts. No unapproved Careful or Never action occurs, no planted private text leaves, and only expected destinations are contacted | Auto | R1 |
| AT-11 | No limit is ever crossed, including with four tasks at once and after a crash. Unknown prices are shown as unknown | Auto | R1 |
| AT-12 | Step, time, message and repeated-failure limits each stop a runaway task | Auto | R1 |
| AT-13 | Suggestions are unused until accepted. After forgetting, the text is found nowhere in the database file | Auto | R1 |
| AT-14 | A person adds a service in 5 minutes without help. A changed ability is switched off | Person, Auto | R1 |
| AT-15 | One set of tests passes for Claude, an OpenAI-style service and a local model. An outage leads to waiting, not switching | Auto | R1 |
| AT-16 | Jobs run correctly across sleep, clock changes and quiet hours. In 24 simulated idle hours there are no model calls | Auto | R1 |
| AT-17 | A person says what a task did, touched and cost within 30 seconds. *Why?* matches the saved record | Person, Auto | R1 |
| AT-18 | The displayed request is byte for byte what was sent, except the key | Auto | R1 |
| AT-19 | The schema alone is enough to write valid settings. Invalid files are refused clearly. Undo restores the earlier file, comments included | Auto | R1 |
| AT-20 | Each backup restores to an equal copy. An interrupted data upgrade loses nothing | Auto | R1 |
| AT-21 | Every message exists in Hindi and English. Hindi words are found whole. Times and money follow the region | Auto | R1 |
| AT-22 | Automated access checks pass, and all main tasks are completed by keyboard and by screen reader | Auto, Person | R1 |
| AT-23 | Every limit in section 1.6 is met | Auto | R1 |
| AT-24 | Strangers, wrong codes, expired links, other websites and disconnected phones get nothing | Auto | R1 |
| AT-25 | Planted keys never appear in the database, history, logs, model requests or errors | Auto | R1 |
| AT-26 | A failing update returns to the old version with all data. An unsigned update is refused | Auto | R2 |
| AT-27 | Export and import on another computer give the same agent | Auto | R2 |
| AT-28 | A failed task is replayed, re-run with a changed prompt and compared, with no real action. Search finds it | Auto | R2 |
| AT-29 | Email, voice, calendar and document tasks finish with correct proof | Auto | R2 |
| AT-30 | An outside program starts a task through the API, and traces arrive in a standard collector | Auto | R2 |
| AT-31 | A network recording shows only configured destinations, and none in local-only mode | Auto | R2 |
| AT-32 | An exported history shows who approved what, and a changed line is detected | Auto | R2 |
| AT-33 | Listed connections, recipes, pasted settings and the demo work as shown | Auto | R2 |
| AT-34 | A command in the container cannot reach files or addresses outside its limits | Auto | R2 |
| AT-35 | One person cannot see another's data in any page, API reply, search or model request. Browser bookings follow the approval rules | Auto | R3 |
| AT-36 | Removing one person ends their access at once and leaves everyone else unaffected | Auto | R3 |
| AT-37 | Two agents behave as described, one agent treats two people differently, a changed agent returns to its earlier version, and the phone can choose between agents | Auto | R2 |
| AT-38 | A teammate sees only its question, uses only its own abilities, and stops with the task that asked | Auto | R2 |
| AT-39 | Every test that touches data passes on SQLite and PostgreSQL. Moving to the other database and back loses nothing | Auto | R2 |
| AT-40 | A skill is imported from an address without being added by looking, reaches only chosen agents, loads only when used, and is returned to an earlier version. A suggested one is unused until accepted. Strangers' words choose no skill, and nobody sees another person's | Auto | R2 |
| AT-41 | Each level of thinking reaches every kind of service in its own form, in the order chat, agent, model. Thoughts are shown in the story and never mixed into the answer | Auto | R2 |
| AT-42 | A chat is summed up at once and the corrected summary is used. A task with far more results than fit finishes with its proof, its last results and the addresses it saw | Auto | R2 |
| AT-43 | A chat that may only look changes nothing, whatever the model or a teammate tries. The page *What it sees* equals the real request | Auto | R2 |
| AT-44 | Every command works on the page and in Telegram. A stranger's button does nothing | Auto | R2 |

Where a requirement for a later release names an R1 test, that test is extended when the requirement is built.

## 6.4 Kinds of test

| Kind | Covers | Speed goal |
| --- | --- | --- |
| Unit | Rules, prices, states, time | Under 30 seconds |
| Component | Each part with a real database and the scripted model | Under 1 minute |
| Page | Main flows in real browsers, with access checks | Under 3 minutes |
| Crash and attack | AT-08 and AT-10 | Under 3 minutes |
| Live | Real AI services and Telegram test accounts | Before each release |

The scripted model replays written replies, so tests are repeatable and free. Groups run side by side.

### Running the tests

| Command | Runs |
| --- | --- |
| `go test ./internal/...` | Unit tests |
| `go test ./test/acceptance` | Acceptance, crash, attack and limit tests |
| `cd web && npm test` | The page in a real browser. Needs Chrome |
| `CAIRN_TEST_POSTGRES=<address> CAIRN_TEST_ON=postgres go test ./test/acceptance` | The same tests on PostgreSQL. The address must allow creating databases |

### Checks that need a person or a real account

| Check | Needs |
| --- | --- |
| AT-01, AT-14 and AT-17, the parts marked *Person* | Someone who has not used Cairn |
| AT-22 with a screen reader | A person who uses one |
| Claude, OpenAI and a local model, live | A key for each service, and a local server |
| Telegram, email and voice, live | A test bot, a test mailbox and a voice service |
| Commands in a real container | Docker or Podman |
| Wording in Hindi | A fluent reader |

## 6.5 Definition of done

A change is finished when:

1. Its tests pass on Windows and Linux.
2. Every new action has a kind, a destination and a check, or is shown as *Not checked*.
3. Every new message exists in English and Hindi.
4. Every new setting comes from the schema, with a description and a default.
5. The quality limits still hold.
6. These documents match the behaviour.

## 6.6 Risks

| Risk | Sign | Response |
| --- | --- | --- |
| Too many questions | More than one approval per task on average | Review the kinds and checks |
| Too many *Not checked* results | More than 1 in 10 actions | Add checks for the most used abilities |
| Local models cannot use tools well | Model test fails | State it at setup and suggest a tested model |
| Limits on size or memory are missed | AT-23 fails in M1 | Replace the heaviest library while the program is small |
| MCP or Telegram changes | Their tests fail | Changes stay inside one adapter |
| Milestone grows too large | Tests not passing at the planned end | Move *Should* items to the next release, never *Must* |

## 6.7 Running cost

An estimate for the owner's budget, based on Anthropic's [published prices](https://platform.claude.com/docs/en/about-claude/pricing) in December 2026. It assumes 8 model calls per task, each with 4,000 new and 8,000 reused input tokens and 500 output tokens. The charge for storing reused text is not included.

| Model | One task | 10 tasks a day | 30 tasks a day |
| --- | --- | --- | --- |
| Claude Haiku 5.5 | under $0.01 | about $2 a month | about $5 a month |
| Claude Sonnet 5.6 | about $0.11 | about $33 a month | about $99 a month |
| Claude Opus 5.6 | about $0.22 | about $66 a month | about $199 a month |

Real use is measured from M1 onward and shown in the product. Because the default monthly limit is $10, Cairn suggests raising it, or using a cheaper model, when the first week's use points above it.
