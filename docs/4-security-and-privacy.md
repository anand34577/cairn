# 4. Security and privacy

## 4.1 Approach

Cairn assumes that the model can be fooled. A web page, email or file can contain text written to mislead it, and no model resists every attempt. Safety therefore comes from limiting what a fooled model can do.

## 4.2 What is protected

| Asset | Protection |
| --- | --- |
| Money, reputation and accounts | Careful actions need a yes |
| Files | Only allowed folders, with copies for undo |
| Keys | System secure store, never shown to the model |
| Private information | Allowed destinations only, visible per task |
| The record of what happened | Append-only history with linked fingerprints |

## 4.3 Trust levels

| Source | Trust | May give instructions |
| --- | --- | --- |
| The owner, signed in or on a linked phone | Full | Yes |
| The settings file, `helper.md`, and the soul and work of an agent | Full | Yes |
| A skill the owner added or accepted | Instructions for its kind of work | Yes, below Cairn's rules |
| Accepted memory | Information | No |
| Files in allowed folders | Private, not trusted as instructions | No |
| Web pages, emails, service replies, forwarded messages | Outside | No |
| The model | Proposes only | No |
| People who are not linked | None | Ignored |

## 4.4 Marked tasks

Two facts are recorded for every task and stay until it ends:

- **`marked`**: it has read text from outside.
- **`read_private`**: it has read the owner's files, memory, mail or a connected account.

| Power | Normal task | Marked | Marked and has read private data |
| --- | --- | --- | --- |
| Look at allowed files and services | Yes | Yes | Yes |
| Undoable actions | Yes | Yes | Yes |
| Reply to the owner | Yes | Yes | Yes |
| Use a standing permission | Yes | Only one that belongs to the running job | Only one that belongs to the running job |
| Open an address copied exactly from the owner, a search result or a page | Yes | Yes | Yes |
| Open an address or search with words the model wrote | Yes | Yes | Asks |
| Other Careful actions | Asks | Asks, with a warning | Asks, with a warning |
| Suggest a memory or a skill | Yes | Yes, labelled as from outside | Yes, labelled as from outside |

The third column matters most: private data, outside instructions and a way to send data out must not come together without the owner.

## 4.5 Threats and controls

| # | Threat | Controls | Remaining risk |
| --- | --- | --- | --- |
| 1 | Hidden instructions in a page, email or file | Marked tasks, the Gate, and a careful reader without abilities that can be switched on | A misleading answer, or a poor but undoable change |
| 2 | Private data hidden in a web address or search | Rule for addresses and words written by the model | A permitted service could itself be hostile |
| 3 | A yes used for something else | Approval tied to exact inputs, single use, expiry | The owner approves without reading |
| 4 | Too many questions, so people stop reading | Few kinds of question, narrow standing permissions | Habit |
| 5 | A connected service changes after review | Definition fingerprint, switched off on change | Behaviour changes behind the same description |
| 6 | A harmful local program added as a service | Clear warning, empty environment, no keys passed except its own | It runs with the owner's rights |
| 7 | Someone finds the Telegram bot | One-time link code, unknown senders ignored | None known |
| 8 | A web page attacks the control page | Same-site cookies, origin and host checks, a token on every change | A weakness in the browser |
| 9 | Another device on the network connects | Listens only on this computer by default | The owner opens it up |
| 10 | Runaway cost | Reservation before each call, task and month limits, repeated failure stop | Prices that are out of date |
| 11 | Keys in logs or history | Keys kept apart, known keys and common patterns removed from logs | A key the owner pastes into chat |
| 12 | Changes to the history | Append-only rules, linked fingerprints | Someone who controls the computer can rebuild it. An exported fingerprint reveals this |
| 13 | A harmful update | Signed releases, checked before installing | Theft of the signing key |
| 14 | A lost phone | Disconnect it from the page or another chat | Use before it is disconnected |
| 15 | Private network addresses reached through the web tool | Private, local and cloud-internal addresses refused after name lookup and after every redirect | None known |
| 16 | A harmful plugin | A plugin has no code, starts switched off and shows everything it brings. Its abilities are reviewed one by one | Misleading instructions, limited by the Gate |
| 17 | One person reads another's data | Every query names the person, roles are checked on each request | The owner controls the computer and its files |
| 18 | An agent gains power through its team | A teammate has only its own abilities, and its marks return to the task that asked | None known |
| 19 | An address is reached through a forged email | Allowed sender, secret word in the subject, and careful actions still ask | Someone who has the mailbox |
| 20 | A harmful skill | It is shown in full with warnings before it is added. It gives no ability, its programs never run, hidden characters are removed, and every action still passes the Gate | Misleading instructions, limited by the Gate |
| 21 | An agent turns a stranger's text into a skill | What an agent writes is a suggestion, labelled as from outside when the task had read outside text, and unused until accepted | The owner accepts without reading |
| 22 | A stranger's message names a skill or a command | Both work only for the signed-in person or the linked phone | None known |

## 4.6 Keys

- Stored in Windows Credential Manager, macOS Keychain or the Linux Secret Service.
- On a server without one, stored in a file encrypted with a passphrase given at start.
- Read by the adapter that needs one, at the moment of the request.
- Never placed in settings, database, history, logs, model requests or error messages.
- Local programs start with an empty environment plus only the variables listed for them.
- Replacing a key is one action, and the old one is deleted.

## 4.7 Access to Cairn

**On the same computer.** Starting Cairn opens the page with a one-time link that signs the browser in. The link works once, within 5 minutes.

**From a phone.** Telegram covers chat, approvals, stop, status and cost without opening the computer to the internet. The page shows a code; the owner sends it to the bot within 10 minutes. After five wrong codes, linking pauses for an hour.

**From another program.** An access key made under Settings, shown once, stored only as a hash and removable at any time.

**From another device.** The page answers only on the same computer, and no setting changes that. An SSH tunnel to the computer works without opening anything to a network.

Sessions last 30 days and can be ended from Settings.

## 4.8 Privacy

**Stored:** only on the owner's computer, or in the PostgreSQL database the owner chose.

**Sent, and to whom:**

| Destination | Receives | When |
| --- | --- | --- |
| The chosen AI company | The model request: chat, matching memory, tool results | Each model call |
| Telegram | Messages and files in that chat. Telegram can read them | When linked |
| Search service | Search words | Each search |
| Websites | The page address and the computer's network address | Each page read |
| Connected services | The inputs of the ability used | Each use |
| Voice service | Voice messages, and the words to speak | When set up |
| Email service | Messages the owner approved, and the owner's own mailbox | When set up |
| The makers of Cairn | Nothing | Never |

- Each task story lists its destinations.
- Traces are off by default. When switched on, message content is left out unless the owner includes it.
- In local-only mode, Cairn works with a local model and the web page, and refuses every outside destination.

## 4.9 Limits stated to the owner

Cairn cannot protect against someone who controls the computer, a yes given without reading, a local program the owner chose to add, or what an AI company does with data after receiving it. The privacy page in the product says this in the same words.
