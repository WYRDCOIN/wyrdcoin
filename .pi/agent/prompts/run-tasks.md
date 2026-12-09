---
description: Pick up and work on tasks in TASKS.md
argument-hint: "[count]"
---

For each bullet points in docs/TASKS.md in order (don't run in parallel):
1. construct a targeted prompt for working on it and give it to the task subagent with `async: false` so it runs in the foreground. If the task requires multiple concrete steps break it up and pass each step in sequence. If it's not complete, construct a new prompt and continue.
2. do a light review of the output to make sure it's satisfactory.
3. delete the bullet point and commit.

continue until ${count:-all} are complete.
