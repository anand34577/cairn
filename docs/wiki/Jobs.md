# Jobs

A job is a request that starts by itself, either at a time or when something changes.

## Ask for one in a chat

Write it as you'd say it:

```
Every Friday at 16:00, check for new late invoices and tell me
```

The agent shows a card with the name, the time and the exact request. Nothing is set up until you say yes.

## Add one on the page

1. Open **Today**, then **Scheduled**.
2. Press **New job**.
3. Write what should be done each time, and choose when.
4. Set the most it may spend each time.

**Own time rule** takes the five-part cron form. `0 7 * * 1-5` means 07:00 from Monday to Friday.

## Watch a page or a file

A job can wait for a web page or a file in a shared folder to change. Checking costs nothing. The AI runs only when there is a change. If the rest of the page changes all the time, name the part you care about.

## When Cairn wasn't running

Choose for each job what happens to a missed run: **Run once when it starts again**, or **Skip it**. Five missed mornings become one run.

Jobs only run while Cairn does. See [Deployment](Deployment) to start it with your computer.

## Let a job act without asking

A card from a job can offer **Always allow for this job**. The permission covers that one action, with a daily limit and an end date. You can take it back at any time.
