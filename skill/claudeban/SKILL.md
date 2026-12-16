---
name: claudeban
description: Work on and manage claudeban tasks (markdown task files moved between drafts/todo/progress/waiting/review/done). Use when your prompt mentions a claudeban task file, or when the user asks to create, log, or move a task.
---

# claudeban

Tasks are markdown files in `~/.claudeban/tasks/<state>/` (or `$CLAUDEBAN_HOME`). The state is the directory:
`drafts` (not ready), `todo` (ready; a watcher starts a session), `progress` (being worked on), `waiting` (blocked on user input or another task), `review` (you believe the work is complete and ready to commit/push; the user only has to check it), `done` (archived).

## When you work on a task

1. Read the task file given in your prompt. The frontmatter has `name` and `project`; the description says what to do.
2. Log meaningful steps with `claudeban log <name> "<what you did or decided>"` (timestamps are added for you). Never edit the frontmatter.
3. **Waiting:** whenever you stop and need something from the user before you can continue (a question, a decision, a choice between options, credentials, a manual step, test results) or depend on another task: log what you need, then `claudeban move <name> waiting`, and ask the user in this session. This applies to every stop that is not "the work is complete", also halfway through or after a partial result.
4. **Review** means only: "I think this is finished; please check it so it can be committed and pushed." Move there only when all of the following are true: the definition of done is met, there are no open questions, and the relevant checks (build, tests, lint) were run. Log a short summary (what changed, how you verified it, what the user should check), then `claudeban move <name> review`. If you are unsure whether the work is complete, ask, and use `waiting` instead. Only move a task to `done` through the closing flow below.
5. **Back to progress:** when the user answers in this session and you continue working (from `waiting`, or from `review` because they want changes), first run `claudeban move <name> progress`, then continue. Every time you stop again, choose `waiting` or `review` with the rules above; never leave a task in `progress` while you wait for the user.
6. Your working directory is the task's `workdir` (a git worktree on a branch named after the task, unless `worktree: false`). Stay in it; the project's main checkout belongs to the user.
   A *scratch task* has no project: `project` is `<claudeban-home>/scratch/<name>/`, `worktree: false`, and there is no git repo or branch. Use that directory freely for notes and files, and skip commit/push/worktree steps unless the user asks for them (for example `git init` in it).
7. Do not commit, push or open PRs unless the task says so.

## Closing a task

When the user says the task is finished (e.g. "klaar", "done", "sluit af"), do not act yet. Ask these three questions in one message (use AskUserQuestion when available):

1. Commit and push the code? (Skip for scratch tasks unless they have a repo. If yes: commit with a clear message and push the task branch; confirm the commit message first if unsure.)
2. Remove the worktree? (Skip when `worktree: false`, which includes scratch tasks. The scratch directory is kept.)
3. Close the tmux window?

Then carry out only the confirmed steps, in this order:

1. Commit and push: `git add` the intended files, `git commit`, `git push -u origin <branch>`. Never include secrets. Stop and report if this fails; do not continue to the next steps.
2. Log the outcome (`claudeban log <name> "closed: pushed=<y/n>, worktree=<removed/kept>, window=<closed/kept>"`) and run `claudeban move <name> done`.
3. Remove the worktree from the project directory, not from inside it: `git -C <project> worktree remove <workdir>`. Do not use `--force`; if it refuses because of uncommitted changes, report that instead. Keep the branch.
4. Close the window last, because it ends this session: `tmux kill-window -t "${CLAUDEBAN_SESSION:-Claude}:=<project-basename>:<name>"` (for scratch tasks the window is `scratch:<name>`). Run it as the final command.

Do not do any of these steps before the user has answered.

If you are told the task was moved back to `progress`, re-read the worklog for new user input and continue.

## Creating tasks

`claudeban new -n <name> [-p <project-dir>] [-s drafts|todo] [-t "<title>"] -d "<description>"`

- `name`: short id plus a few words of title, such as `ABC-123 fix login redirect`; it must be unique. The board and the tmux window show only the name, so it must tell the user what the task is about. Keep it under ~40 characters and avoid `:` and quotes.
- `project`: the directory the session will run in. Omit `-p` for a scratch task: a session not tied to any project or branch, running in its own directory under `scratch/`. Use this for research, questions, notes or one-off work.
- Git projects get their own worktree and branch automatically; pass `--no-worktree` only when the task must change the main checkout.
- Default state is `drafts`. Use `todo` only when the user asks for the task to start right away.
- Write the description so a fresh session can do the work without more context: goal, constraints, relevant files, definition of done.

## Drafting a task from a request (Jira issue, idea, bug report)

When the user asks for a draft of a task, do not create the file right away. A draft is the briefing for a fresh session that has no context, so gather what that session needs first.

1. **Collect the source.** For a Jira key or URL, read the issue with the Atlassian tools (summary, description, acceptance criteria, comments, links, subtasks). For other input, use what the user gave. Look at the project directory (README, relevant files, recent commits) when the project is known; do not guess file paths.
2. **Find the gaps.** Check this list against what you have:
   - Goal: what must be true when done, and why.
   - Project: which directory? Or is it a scratch task (no project)?
   - Scope: what is explicitly out of scope?
   - Constraints: branch or base, compatibility, tests, style, deadlines.
   - Definition of done: how the user verifies it.
   - Dependencies: other tasks, access, credentials, decisions still open.
   - Whether the session may commit, push or open a PR.
3. **Ask once, only what is missing.** Put all open questions in one message (use AskUserQuestion when available), each with a recommended default you derived from the source. Do not ask what the issue or the code already answers. If nothing is unclear, skip the questions and show the draft.
4. **Create the draft** with `claudeban new` in state `drafts`, never `todo` unless the user says to start it. Make `name` the Jira key (when there is one) followed by a short title, for example `ABC-123 fix login redirect`, so the overview is readable. The same name is used for `claudeban log` and `claudeban move`; quote it.
5. **Write the description** so it stands alone: goal, context and a link or key to the source, constraints, relevant files, open points, definition of done. Quote requirements from the source instead of paraphrasing them loosely. List unresolved assumptions under "Open points" so the working session asks about them.
6. **Report** the path and a 2-3 line summary. Tell the user which assumptions you made, and that moving it to `todo` starts a session.

`claudeban status` lists all tasks.
