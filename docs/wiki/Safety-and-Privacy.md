# Safety and privacy

An AI can be fooled. A web page or an email may contain text written to mislead it, and no model resists that every time. So Cairn doesn't rely on the AI to behave. Ordinary code checks every action.

## What needs your yes

| Kind | Examples | What happens |
| --- | --- | --- |
| Look | Search, read a page, read a shared file | Runs |
| Can be undone | Change a file, write a draft | Runs, and you can undo it |
| Careful | Send, buy, delete for good, add a job | Asks you |
| Never | Read your keys, change Cairn's settings | Refused |

If a task has read both your private data and text from outside, Cairn also asks before it opens an address or runs a search in words the AI made up. That's the way a tricked agent would leak something.

## What leaves your computer

| Goes to | What | When |
| --- | --- | --- |
| The AI company you chose | Your chat, matching memory, results of steps | Each time the AI is asked |
| Telegram | Messages and files in that chat | If you linked a phone |
| Your search service | The search words | Each search |
| Websites | The page address and your network address | Each page it opens |
| Services you connected | The values of the ability it used | Each use |
| The makers of Cairn | Nothing | Never |

Each task story lists who received data.

To keep everything at home, use a model on your computer and switch on **Settings**, **Safety**, local only. Web, phone and email then stop working.

## Keys

Keys are kept in the secure store of your system. They're never in the settings file, the database, a backup or a request to the AI.

## Spending

Cairn sets aside the most a request could cost before it sends it. If that would cross your limit, the request isn't sent. For a model Cairn has no price for, enter the price under **Connections**, **AI models**. Until then, only the number of steps limits a task.

## What Cairn can't protect you from

- Someone who controls your computer
- A yes you gave without reading
- A program you chose to add as a service
- What an AI company does with your data after receiving it

The [threat model](https://github.com/anand34577/cairn/blob/main/docs/4-security-and-privacy.md) goes into detail.
