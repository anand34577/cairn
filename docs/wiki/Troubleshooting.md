# Troubleshooting

Start with the health check. It looks at the settings, the data, the AI and the page:

```bash
./cairn doctor
```

Each line begins with `ok` or `PROBLEM`, and a problem says what to do. If that doesn't help, search this page for the message you see.

## Starting and signing in

### That link has expired or was already used.

The link works once, for five minutes. Run `./cairn sign-in` to get a new one.

### You are not signed in.

You've been signed out, or opened the address without its link. Run `./cairn sign-in` and open what it prints.

### This request did not come from Cairn's own page.

You opened the page under another name or through a proxy. Use `http://127.0.0.1:8787` and nothing else.

### Cairn is not answering.

The program has stopped, or the computer was asleep. Look at the window where it runs, and start it again if needed. The page reconnects by itself.

### This computer's secure store did not accept the key.

Linux servers often have no secure store. Set `CAIRN_KEY_PASSPHRASE` to at least 12 characters and restart. See [Installation](Installation).

## The AI

### No AI is chosen yet.

Open **Connections**, **AI models**, and add a model.

### The AI service did not accept the key.

The key is wrong, or was deleted at the service. Make a new one there, and paste it under **Connections**, **AI models**, **Change**.

### The AI service does not know this model.

The model name has a typing mistake, or your account can't use it. Copy the exact name from the service. For Ollama, `ollama list` shows it.

### Your account with the AI service has no credit left.

Add credit at the AI service. This is separate from Cairn's own limit.

### The AI service is not answering.

The service is down, or your computer is offline. For a model at home, check that Ollama or LM Studio is running. Cairn retries by itself. You can also set a second choice, so it has something to fall back on.

### No AI program was found running.

Cairn looks for a program that's already running. Start it, wait until it's ready, and press **Look again**.

### The AI used this ability wrongly.

The model called a tool in the wrong way. It usually corrects itself on the next step. If you see this often, the model is too small for the work.

## Limits

### This month's limit is reached. Nothing more will be spent.

Raise `limits.month` under **Settings**, **Limits**, or wait for the next month.

### I stopped because this task reached its limit.

One task may spend 0.50 by default. Raise the limit for a task, or ask for a smaller piece of work.

### I stopped because this task took too many steps.

The agent was probably going round in circles. Open the story to see where, then ask again more exactly.

### There was no answer in time.

The question waited longer than an hour. Ask again, or raise `limits.approval_minutes`.

## Files and web

### No folder is shared yet.

Share one under **Settings**, **Folders**.

### This is outside the folders you shared.

The file is in a folder you haven't shared. Share that folder, or move the file.

### This folder is only for reading.

The folder is shared without changes. Stop sharing it, then share it again with **May change files** ticked.

### No web search is set up.

Search works by itself with Claude. With another AI, set `search.source` to `brave` or `searxng` under **Settings**, **Web search**.

### The file was changed since, so undo would lose that work.

You or another program edited the file after Cairn did. Cairn won't overwrite that. Change the file by hand.

## Phone and services

### Telegram is not ready.

Paste the key from @BotFather under **Settings**, **Telegram**. See [Telegram and commands](Telegram-and-Commands).

### The service changed this ability. Review it first.

Open **Connections**, **Services**, read the new description, and switch the ability on again if it still suits you.

### You must sign in to this service again.

The sign-in has run out. Open **Connections**, **Services**, and sign in again.

### Docker or Podman is not running.

Commands run in a container, so Docker or Podman has to be started first. Or switch `safety.shell` off.

### There was no answer, so nobody knows whether it happened.

The connection broke after the request was sent. Check at the service whether it happened before you try again, or it may happen twice.

## Chats

### A task in this chat is still running.

Wait for the task to finish, or type `/stop`.

### There is nothing to sum up yet.

The chat is still short. There's no need to sum it up.

## Building

### go: go.mod requires go >= 1.26

Your Go is too old. Install a newer one from [go.dev/dl](https://go.dev/dl/), and open a new terminal.

### another program is using 127.0.0.1:8787

Something else has taken the port. (If it were Cairn itself, you'd see "Cairn is already running" and get a new sign-in link.) Use another port:

```bash
CAIRN_CHANNELS_WEB_LISTEN=127.0.0.1:8790 ./cairn
```

In PowerShell:

```powershell
$env:CAIRN_CHANNELS_WEB_LISTEN = "127.0.0.1:8790"; .\cairn.exe
```

## Still stuck?

[Open an issue](https://github.com/anand34577/cairn/issues) with the output of `./cairn doctor` and the message you saw. Leave out keys, sign-in links and private text.
