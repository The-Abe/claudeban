---
name: claudeban
description: Work on and manage claudeban tasks (markdown task files moved between drafts/todo/progress/waiting/review/done). Use when your prompt mentions a claudeban task file, or when the user asks to create, log, or move a task.
---

# claudeban

Tasks are markdown files in `~/.claudeban/tasks/<state>/` (or `$CLAUDEBAN_HOME`). The state is the directory:
`drafts` (not ready), `todo` (ready; a watcher starts a session), `progress` (being worked on), `waiting` (blocked on user input or another task), `review` (done by you, user must confirm), `done` (archived).

## When you work on a task

1. Read the task file given in your prompt. The frontmatter has `name` and `project`; the description says what to do.
2. Log meaningful steps with `claudeban log <name> "<what you did or decided>"` (timestamps are added for you). Never edit the frontmatter.
3. If you need a user decision or depend on another task: log the question, then `claudeban move <name> waiting`, and ask the user in this session.
4. When the work is finished: log a short summary (what changed, what to verify), then `claudeban move <name> review`. Only move a task to `done` through the closing flow below.
5. Your working directory is the task's `workdir` (a git worktree on a branch named after the task, unless `worktree: false`). Stay in it; the project's main checkout belongs to the user.
6. Do not commit, push or open PRs unless the task says so.

## Closing a task

When the user says the task is finished (e.g. "klaar", "done", "sluit af"), do not act yet. Ask these three questions in one message (use AskUserQuestion when available):

1. Commit and push the code? (If yes: commit with a clear message and push the task branch; confirm the commit message first if unsure.)
2. Remove the worktree? (Skip when `worktree: false`.)
3. Close the tmux window?

Then carry out only the confirmed steps, in this order:

1. Commit and push: `git add` the intended files, `git commit`, `git push -u origin <branch>`. Never include secrets. Stop and report if this fails; do not continue to the next steps.
2. Log the outcome (`claudeban log <name> "closed: pushed=<y/n>, worktree=<removed/kept>, window=<closed/kept>"`) and run `claudeban move <name> done`.
3. Remove the worktree from the project directory, not from inside it: `git -C <project> worktree remove <workdir>`. Do not use `--force`; if it refuses because of uncommitted changes, report that instead. Keep the branch.
4. Close the window last, because it ends this session: `tmux kill-window -t "${CLAUDEBAN_SESSION:-Claude}:=<project-basename>:<name>"`. Run it as the final command.

Do not do any of these steps before the user has answered.

If you are told the task was moved back to `progress`, re-read the worklog for new user input and continue.

## Creating tasks

`claudeban new -n <name> -p <project-dir> [-s drafts|todo] [-t "<title>"] -d "<description>"`

- `name`: short id such as an RFC id or branch name; it must be unique.
- `project`: the directory the session will run in.
- Git projects get their own worktree and branch automatically; pass `--no-worktree` only when the task must change the main checkout.
- Default state is `drafts`. Use `todo` only when the user asks for the task to start right away.
- Write the description so a fresh session can do the work without more context: goal, constraints, relevant files, definition of done.

`claudeban status` lists all tasks.
