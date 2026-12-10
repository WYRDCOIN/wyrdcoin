# `/run-tasks` workflow

`/run-tasks` works through the bullet points in the `TASKS.md` file in the
current working directory, one at a time: it builds a targeted prompt for each
bullet, delegates it to the task subagent in the foreground (`async: false`),
reviews the result, deletes the bullet, and commits. An optional numeric
argument limits how many tasks are worked on (`/run-tasks 3`); with no
argument, it continues until all bullets are complete.

## Global setup (any repository)

Pi loads prompt templates from personal configuration under
`~/.pi/agent/prompts/`, which makes `/run-tasks` available in every working
directory without trusting any project. Install the tracked template from this
repository as a personal template:

```bash
mkdir -p ~/.pi/agent/prompts
cp .pi/prompts/run-tasks.md ~/.pi/agent/prompts/run-tasks.md
```

Run `/reload` in an active Pi session (or restart Pi) after copying. Because
the template reads `TASKS.md` from the invocation's current working directory,
the same command works in any repository that keeps its task list there.

## Project-local copy

This repository also keeps the template at `.pi/prompts/run-tasks.md` (the
conventional project template directory). Pi loads project templates only
after project trust is granted for the folder, so the personal copy above is
the preferred way to use `/run-tasks` outside this repository.

## Requirements in a repository

- A `TASKS.md` file in the directory Pi is invoked from, with one bullet
  point per task.
- A `task` subagent definition available to Pi (in this repository:
  `.agents/agents/TASK.md`, used via the `pi-subagents` extension).
- Permission for the workflow in `AGENTS.md` (this repository already grants
  it for `/run-tasks`).