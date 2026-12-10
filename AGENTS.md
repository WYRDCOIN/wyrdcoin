overall project info is in README.md as well as subdir-specific readmes
a fork of nano is used as the crypto implementation, this is an implementation detail and shouldn't be exposed in the API.

Requests to run `/run-tasks` authorize use of the task subagent described in `.agents/agents/TASK.md`. Follow the `run-tasks` prompt template (project-local at `.pi/prompts/run-tasks.md`, or the personal copy under `~/.pi/agent/prompts/`) for task selection, sequential delegation, review, and completion; no additional delegation confirmation is needed for that workflow. Setup and global-install instructions are in `docs/RUN_TASKS.md`.
