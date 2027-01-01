# Skills

A skill is a written way of doing one kind of work, like your weekly report. The agent sees only its one-line description until it needs the skill, so having many skills costs little.

![The skills page with two skills](images/screenshot-skills.png)

## Add a ready-made skill

1. Open **Agents**, then **Skills**.
2. Press **Ready-made skills** and add the one you want.

There are six: `compare-options`, `meeting-notes`, `reply-to-mail`, `simple-words`, `study-helper` and `weekly-review`.

## Import a skill

Cairn uses the `SKILL.md` form, so skills written for Claude or OpenClaw work here too.

1. Press **Import a skill**.
2. Choose a `.md` or `.zip` file, enter a web address, or paste the text.
3. Read what it says. Cairn points out anything unusual, such as web addresses or programs.
4. Press **Add** if you're happy with it.

Programs inside a skill are kept as text and never run.

## Write a skill

Press **Write a skill**, and explain the work as you would to a new colleague. Saved as a file, a skill looks like this:

```markdown
---
name: weekly-report
description: Writes my weekly report. Use when I ask for the report or send notes of the week.
---

1. Ask which week, if I did not say.
2. Begin with the three most important results, with numbers.
3. Keep it under one page.
```

The description decides when the skill is used. Say what it does and when it applies.

| Part | Limit |
| --- | --- |
| Name | Small letters, numbers and dashes, up to 40 characters |
| Description | 1,000 characters |
| Instructions | 50,000 characters |
| Extra text files in a zip | 20 |

## Choose who has it

Press **Who may use it** on a skill. It can belong to every agent or to the ones you pick. You can also switch skills on and off on the agent itself.

## Use a skill

Just ask, and the agent loads the skill if it fits. To be sure, type its name: `/weekly-report for June`. In Telegram, write `/weekly_report`, because Telegram doesn't allow dashes in commands.

## When an agent suggests a skill

After a task, an agent may write down how it worked. The suggestion appears at the top of the Skills page and isn't used until you accept it. Read it first, above all if it says the task had read text from outside.
