# Cairn documentation

**Cairn is a personal AI assistant that does real work in your own accounts and can always show you what it did.** It runs on your computer as one small program. You talk to it in a web page, in Telegram or by email.

| Document | Answers |
| --- | --- |
| [1. Requirements](1-requirements.md) | What must it do, for whom, and in which release? |
| [2. Architecture](2-architecture.md) | How is it built, and why this way? |
| [3. Data and interfaces](3-data-and-interfaces.md) | What are the exact tables, settings, commands and API? |
| [4. Security and privacy](4-security-and-privacy.md) | What can go wrong, and what stops it? |
| [5. User experience](5-user-experience.md) | What does a person see, and in which words? |
| [6. Build and test plan](6-build-plan.md) | What is built first, and how do we know it works? |
| [Interactive diagram](diagrams/cairn-architecture.html) | The architecture at a glance. Open it in a browser |

**Where to start:** the owner reads 1 and 5. A developer reads 2, 3 and 6. Anyone reviewing safety reads 4.

## Product principles

When a choice is unclear, the earlier principle wins.

1. **One gate.** Everything that touches the outside world passes one piece of code that checks permission, cost and destination.
2. **The program judges, not the model.** The model proposes. Ordinary code decides whether an action is allowed, whether it happened, and whether a task is done.
3. **One word for one thing.** The page, the chat, the settings file and the code use the same words.
4. **Idle is free.** No model runs unless a person asks or a job is due.
5. **Small enough to understand.** One program, one database, one settings file.

## Words used everywhere

| Word | Meaning |
| --- | --- |
| **Agent** | The assistant that does the work. Each has its own soul, way of working, model and abilities |
| **Soul** | Who an agent is and how it speaks |
| **Skill** | A written way of doing one kind of work, loaded when it is needed |
| **Team** | Agents that an agent may ask for help |
| **Wishes** | How one person wants to be treated |
| **Owner** | The person who controls Cairn |
| **Plugin** | One file that adds agents, skills, ready-made requests and connections |
| **Task** | One job, from a request to its result |
| **Step** | One thing done inside a task |
| **Action** | A step that touches files, the web or a service |
| **Gate** | The code that allows, asks about or refuses an action |
| **Proof** | The evidence that an action happened |
| **Permission** | What the agent may do without asking |
| **Standing permission** | A yes given in advance for one narrow, repeated action |
| **Connection** | An AI model, a chat app or a service the agent can use |
| **Ability** | One thing a connection can do, such as "search mail" |
| **Job** | A task that starts by itself on a schedule |
| **Marked task** | A task that has read text from outside, and so has fewer powers |

## Releases

| Release | Who it is for | Summary |
| --- | --- | --- |
| **R1** | The owner | Chat on the web and Telegram, files, web, services, jobs, memory, proof, budget |
| **R2** | The public (version 1.0) | Agents and teams, skills, choices for each chat, personal wishes, plugins, PostgreSQL, email, voice, replay, safe self-update, export, shell in a container |
| **R3** | Households and small teams | Several people with separate histories, roles and limits |

## Licence

Cairn is published under the [MIT licence](../LICENSE).
