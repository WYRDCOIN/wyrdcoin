overall project info is in README.md as well as subdir-specific readmes
a fork of nano is used as the crypto implementation, this is an implementation detail and shouldn't be exposed in the API.

Requests to run `/run-tasks` authorize use of the task subagent described in `.agents/agents/TASK.md`. Follow `.pi/agent/prompts/run-tasks.md` for task selection, sequential delegation, review, and completion; no additional delegation confirmation is needed for that workflow.
