# 5. User experience

## 5.1 Principles

- **One screen, one purpose.** Five pages and no hidden modes.
- **Depth on request.** Every item has *Details*. Beginners never need it, and experts never need another product.
- **Say it in words.** Every state has a symbol and a word, never colour alone.
- **Ask rarely, and make it count.**
- **Nothing is a dead end.** Each problem offers a next step.

## 5.2 Pages

| Page | Purpose | Contains |
| --- | --- | --- |
| **Chat** | Talk and give work | Messages, files, progress, thoughts, approval cards, and the choices for this chat |
| **Today** | See what is happening | Needs you, working, recent. Tabs: Now, Scheduled, History. Search |
| **Agents** | Who works for you, and what they know | Tabs: Agents, Skills, Abilities, Memory, You |
| **Connections** | What it can use | Tabs: AI, Services, Phone, Plugins, Health |
| **Settings** | How it behaves | Limits, privacy, people, folders, backups, this program |

A task story opens from any place that mentions the task. On a phone, the five pages are a bottom bar.

## 5.3 First run

```text
┌──────────────────────────────────┐   ┌──────────────────────────────────┐
│  Three questions, and you're     │   │  Step 2 of 2                     │
│  ready                           │   │  What may it touch first?        │
│  Step 1 of 2                     │   │                                  │
│  Which AI should your agent use? │   │  (•) Only the web                │
│  ▸ Not sure which one?           │   │      Not sure? Keep this.        │
│  (•) Claude                      │   │  ( ) The web and one folder      │
│  ( ) An AI on this computer      │   │                                  │
│  ( ) Another service             │   │  [ Start talking ]               │
│  ( ) Just look around            │   │                                  │
│  Key  [ ******** ]               │   │                                  │
│  Most to spend each month [ 10 ] │   │                                  │
│  [ Save and test ]               │   │                                  │
└──────────────────────────────────┘   └──────────────────────────────────┘
```

| Answer | What happens |
| --- | --- |
| "Not sure which one?" | A short comparison: a cloud service (better, costs money), this computer (private, weaker), or looking around without an AI |
| "An AI on this computer" | Cairn looks for a running local model server. If none is found, it links to one |
| "The web and one folder" | A folder is chosen on the page. Changing files in it is a separate tick |

The AI is tested before the second step. The monthly limit is asked only where the AI costs money. Afterwards Cairn offers ready-made requests, and points to Connections for the phone and services.

### Chat

```text
┌────────────────────────────────────────────────────────────┐
│  Mira                            [ This chat ] [ New chat ]│
├────────────────────────────────────────────────────────────┤
│                                 ┌────────────────────────┐ │
│                                 │ Which bills are open?  │ │
│                                 └────────────────────────┘ │
│  Two bills are open: 119 and 120.                          │
│  ▸ How it was done (2)                                     │
│  ✓ Checked · 0.02 · 6 s   What happened  Copy  Answer again│
├────────────────────────────────────────────────────────────┤
│  [ Write a message, or / for commands           ] [ Send ] │
│  Claude Sonnet 5.6 · Thinking: a lot · Only look ▾         │
└────────────────────────────────────────────────────────────┘
```

The line below the message box always says which AI answers and what was chosen. Pressing it opens *This chat*:

| Choice | Effect |
| --- | --- |
| AI model, Thinking | For this chat only |
| Only look | The agent can read and search, and change nothing |
| Show with each answer | Only the answer, steps and thoughts folded, or everything open |
| Abilities, Skills | What the agent has here. Abilities can be taken away |
| Room in this chat | How full it is, *Sum up now*, and the summary, which can be corrected |
| Name, keep on top, download, delete | The chat itself |

Typing `/` opens a list of skills and commands, used with the arrow keys and Enter.

## 5.4 Today

```text
┌────────────────────────────────────────────────────────────┐
│  Today          Now · Scheduled · History      Spent 0.42  │
├────────────────────────────────────────────────────────────┤
│  ● Needs you   Reply to Ravi about Tuesday        [ Open ] │
│  ◌ Working     Comparing phone plans, page 2 of 3 [ Stop ] │
├────────────────────────────────────────────────────────────┤
│  ✓ Checked        Renamed 80 photos       0.03   [ Undo ]  │
│  ✓ Confirmed      Added page to Notion    0.11             │
│  ? Not checked    Posted form to school   0.05   [ Why ]   │
│  ! Unknown        Message to Anil         0.02   [ Check ] │
│  ✕ Did not work   Read bank PDF           0.02   [ Retry ] │
└────────────────────────────────────────────────────────────┘
```

## 5.5 Task story

```text
  Renamed 80 photos                       ✓ Checked · 0.03 · 41 s

  You asked   "Rename the trip photos by date"
  1  Looked   at 80 files in Trip                         0.4 s
  2  Thought  Claude Sonnet 5.6                    0.03   9.1 s
  3  Changed  80 file names              ✓ Checked        1.2 s
  Result      All 80 renamed. The old names are saved.

  Data went to   Anthropic

  [ Undo ]  [ Why? ]  [ Try again ]  [ Details ]
```

*Details* shows inputs and outputs, the exact request, tokens, times and codes.
*Why?* shows recorded facts: what had been read, which rule allowed the step, and who said yes and when.

## 5.6 Approval card

```text
  Send an email?
  To       ravi@example.com        from your contacts
  Says     "Tuesday at 4 works."   written by the agent
  Why      You asked: "tell Ravi Tuesday works"

  [ Yes, send ]   [ No ]   [ Change it ]
```

- The button names the action, never "OK".
- Values from outside text come first, with "This came from a web page".
- *Change it* opens a text box. The answer returns to the task as an instruction, and a new card follows.
- *Yes, for this task* appears only for searches and pages, never for sending, buying or deleting.
- *Always allow for this job* appears only on cards that belong to a job and may have a standing permission. It asks for a limit and an end date.
- After an answer, the card is replaced by the result in every place it was shown.

### Agents

```text
┌────────────────────────────────────────────────────────────┐
│  Agents    Agents · Skills · Abilities · Memory · You      │
├────────────────────────────────────────────────────────────┤
│  Cairn        Everyday help                       [ Chat ] │
│  Researcher   Finds and compares, names sources   [ Chat ] │
│               Team: Writer · 3 abilities                   │
└────────────────────────────────────────────────────────────┘
```

An agent's page asks in plain words: *What is it called? What is it for? Who is it? How does it work? What may it use? Whom may it ask?* A new agent can start from a ready-made one, and any agent can be saved as a plugin file.

*What it sees* shows every part of what an agent is told, with its size, what it can do, and why it cannot do the rest.

**Skills** lists each skill with who has it, when it is used and where it came from. Suggestions of agents come first. A skill can be taken from the ready-made ones, imported, or written. Importing shows the whole text and everything that stands out before *Add* appears.

**Abilities** lists everything agents could do. Each ability says whether it only looks, can be undone or asks first, and has one button for each agent to give it or take it away.

**You** holds what every agent should know about the person: name, manner, length, language and wishes, for all agents or for one.

## 5.7 Pictures

| Picture | Question it answers | Where |
| --- | --- | --- |
| **Timeline** | What happened in what order, and where did the time go? | Task story |
| **Data trail** | Which companies received something? | Task story |
| **Spending by day** | Am I on track, and what costs most? | Today, from the amount spent |
| **What the model saw** | How much was my words, memory, tools or web pages? | Task story, Details |

Each picture has a table with the same information for screen readers.

## 5.8 Telegram

| The owner sends | Result |
| --- | --- |
| Any message or file | A task, or an answer |
| `/status` | What is running and what needs an answer |
| `/stop` | Stops the current task |
| `/stopall` | Stops everything and pauses jobs |
| `/spent` | Cost today and this month |
| `/new` | Starts a fresh chat with the same agent |
| `/agent` | Shows the agents as buttons. `/agent Gardener` chooses one directly |
| `/model`, `/think` | Chooses the AI, or how long it thinks, for this chat |
| `/look` | Only look, or everything again |
| `/skills`, `/tools` | What the agent knows and can do. `/weekly_report for June` uses a skill |
| `/context`, `/tidy` | How full the chat is, and a summary to make room |
| `/again`, `/undo` | Repeats the last request, or undoes the last change |
| `/memory`, `/remember`, `/jobs`, `/me`, `/language` | What is remembered, a new fact, what runs by itself, what is chosen, the language |
| `/help` | All commands |

The same commands work in the chat on the page. They cost nothing, except `/tidy`, which asks the AI for a summary. Choices appear as buttons. Names used elsewhere, such as `/compact`, `/retry` and `/usage`, work too.

Progress uses one changing line. The final result is one message with its proof line.

## 5.9 Words

| Rule | Write | Avoid |
| --- | --- | --- |
| Say what happened, then what to do | "Notion did not accept the key. Sign in again." | "401 Unauthorized" |
| Name the thing | "Send email" | "Execute action" |
| Be exact about doubt | "I don't know if this was sent." | "It may have been processed." |
| No blame | "That code has expired." | "Invalid input." |
| Short | One or two sentences | A paragraph |

### Standard messages

| Code | English | Hindi |
| --- | --- | --- |
| `reason.model_unavailable` | The AI service is not answering. | AI सेवा जवाब नहीं दे रही है। |
| `reason.month_limit` | This month's limit is reached. Nothing more will be spent. | इस महीने की सीमा पूरी हो गई है। अब और खर्च नहीं होगा। |
| `reason.task_limit` | I stopped because this task reached its limit. | इस काम की सीमा पूरी होने पर मैंने इसे रोक दिया। |
| `reason.approval_expired` | There was no answer in time. | समय पर जवाब नहीं मिला। |
| `reason.ability_changed` | The service changed this ability. Review it first. | सेवा ने यह क्षमता बदल दी है। पहले इसे देखें। |
| `note.job_late` | "{name}" was due at {time}. Cairn was not running then, so it runs now. | "{name}" {time} पर होना था। तब Cairn नहीं चल रहा था, इसलिए अब हो रहा है। |
| `note.linked` | This phone is linked to {name}. Write what you need, or /help. | यह फ़ोन {name} से जुड़ गया। जो चाहिए लिखें, या /help। |

All text lives in translation files. A build fails if any message is missing in either language. A fluent Hindi speaker reviews the wording before R1 ships.

## 5.10 Look and feel

| Element | Value |
| --- | --- |
| Type | The system's own fonts, with Noto Sans Devanagari where a system lacks Hindi letters |
| Base size | 16 px, line height 1.5 |
| Spacing | Steps of 4 px |
| Width | Reading column up to 720 px |
| Themes | Light and dark, following the system |
| Colour | Neutral greys with one accent. Green, amber and red only for results |
| Movement | Only to show progress. Off when the system asks for less motion |
| Touch targets | At least 44 px |

## 5.11 Access

- Everything works by keyboard, in a logical order with a visible focus ring.
- New results and questions are announced to screen readers without moving focus.
- Contrast is at least 4.5:1 for text and 3:1 for controls.
- The page works at 200% zoom and at 320 px width without sideways scrolling.
- Time limits are shown. An expired approval can always be asked again.

## 5.12 States every page must handle

Empty, loading, partly loaded, failed, offline and "Cairn is restarting". An empty page says what will appear there and offers one action.
