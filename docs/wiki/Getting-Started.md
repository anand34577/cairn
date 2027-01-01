# Getting started

This takes about ten minutes. You need the program from [Installation](Installation), and either a key for an AI service or a model on your own computer. With neither, you can still look around.

## 1. Look around first (optional)

```bash
./cairn demo
```

This opens Cairn with invented accounts and made-up replies. It costs nothing and doesn't touch your own data. Press Ctrl+C when you've seen enough.

## 2. Start Cairn

```bash
./cairn
```

Your browser opens by itself and you're signed in. The terminal shows something like this:

```
Cairn is running. Open this link to sign in (it works once, within 5 minutes):

  http://127.0.0.1:8787/#sign-in=…

Press Ctrl+C to stop.
```

If no browser opens, copy the link into one yourself.

## 3. Choose an AI

The page asks which AI your agent should use.

| Choice | Pick it when | What you enter |
| --- | --- | --- |
| Claude | You want good answers and don't mind paying per use | A key from Anthropic |
| On this computer | You want everything to stay at home | Nothing. Start Ollama, LM Studio or llama.cpp first |
| Another service | You already pay for an OpenAI-style service | Its address, model name and key |
| Just look around | You want to decide later | Nothing |

For a paid AI, enter the most to spend each month. Ten dollars is filled in. Then press **Save and test**.

The test asks the model a few small things and tells you what it can do. "Can use tools" matters most: without it, the agent can talk but can't do any work.

## 4. Choose what it may touch

**Only the web** is the safe first choice. With **The web and one folder**, you pick a folder it may read. **May change files** is a separate tick.

Press **Start talking**.

## 5. Ask for something

Try one of these:

- `Compare the two cheapest trains from Porto to Lisbon tomorrow morning`
- `What is in my folder, and which files are the largest?`
- `Remember that I like short answers`

Under each answer you'll see a word such as **Checked**, the cost and the time. Press **What happened** to read every step.

## What's next

- Use it from your phone: [Telegram and commands](Telegram-and-Commands)
- Let something run by itself: [Jobs](Jobs)
- Have it start with your computer: [Deployment](Deployment)
