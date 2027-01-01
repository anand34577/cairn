# Everyday use

Cairn has five pages. **Chat** is where you ask. **Today** shows what's running and what needs you. **Agents** holds your agents, skills and memory. **Connections** holds the AI, your phone and services. **Settings** holds limits, folders, people and backups.

## Ask for something

1. Open **Chat** and write what you need. Enter sends, and Shift+Enter starts a new line.
2. Add a file with the paperclip, or drop it on the page.
3. Watch the steps, or go and do something else. The task carries on.

You can write the next message while a task is running. It waits its turn.

## Answer its questions

Before a careful action, such as sending an email or deleting a file for good, you get a card:

![A card that asks before adding a job for every Friday at 16:00](images/screenshot-approval.png)

Read the values, then choose:

- **Yes** allows exactly this, once.
- **No** tells the agent to leave it.
- **Change it** lets you write what should be different. You'll get a new card.

No answer counts as no. By default you have an hour.

## See how it was done

**How it was done** under an answer folds out the steps and thoughts. **What happened** opens the whole story, where each stone is one step:

![A task story with its steps, times and costs](images/screenshot-story.png)

From there you can read exactly what the AI was sent, see which companies received data, and run the task again as a test.

## What the result words mean

| Word | Meaning |
| --- | --- |
| Checked | Cairn looked afterwards, and it really happened |
| Confirmed by the service | The service said it happened, and Cairn relies on that |
| Done | There was nothing to check, for example when it only read something |
| Not checked | It probably happened, but Cairn couldn't look |
| Unknown whether it happened | The connection broke at a bad moment. Look for yourself before you try again |
| Did not work | It failed. The story says why |

## Undo a change

Open the task and press **Undo** beside the step, or type `/undo` in the chat. Cairn keeps copies of changed files for 30 days. If you've edited the file since, it refuses, so your own work isn't lost.

## Share a folder

1. Open **Settings**, then **Folders**.
2. Press **Share a folder** and choose one.
3. Tick **May change files** only if agents should write there.

Agents can't open files anywhere else. You can't share a whole disk or the folder with Cairn's own data.

It reads text, PDF, Word, Excel, CSV, calendar files and pictures. It writes Word, Excel, CSV, Markdown, plain text, HTML and calendar files. It can't create PDFs.

## Choose how one chat works

Press the line under the message box, which shows the current AI. Here you can change the model, how long it thinks, which abilities it has and how much you see. **Only look** lets it read and search but change nothing. These choices apply to this chat only.

## When a chat gets long

An AI can only read so much at once. At 70% of that, Cairn sums up the older part and sends the summary instead. Your messages all stay and can still be searched. You can read and correct the summary under **This chat**, or type `/tidy keep the prices` to do it now.

## Memory

Tell an agent `Remember that my sister lives in Pune`, or add facts under **Agents**, **Memory**. An agent can suggest a fact too, but it isn't used until you accept it.

## Find something again

**Today**, **History** searches tasks, chats, files and memory.

![The history with finished tasks, their results and costs](images/screenshot-history.png)
