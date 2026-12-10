---
description: Work through the tasks listed in TASKS.md in the current folder
argument-hint: "[count]"
---

For each bullet point in the TASKS.md file in the current working directory, in order (don't run in parallel). If there is no TASKS.md in the current folder, stop and say so.

1. construct a targeted prompt for working on it and give it to the task subagent with `async: false` so it runs in the foreground. If the task requires multiple concrete steps break it up and pass each step in sequence. If it's not complete, construct a new prompt and continue.
2. do a light review of the output to make sure it's satisfactory.
3. delete the bullet point and commit.

continue until ${1:-all} are complete.