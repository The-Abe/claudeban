---
name: claudeban
description: Work on and manage claudeban tasks (markdown task files moved between drafts/active/review/done). Use when your prompt mentions a claudeban task file, or when the user asks to create, log, or move a task.
---

# claudeban

Tasks are markdown files in `~/.claudeban/tasks/<state>/` (or `$CLAUDEBAN_HOME`). The state is the directory:
`drafts` (not ready), `active` (ready or being worked on; a watcher starts a session for new tasks), `review` (you believe the work is complete and ready to commit/push; the user only has to check it), `done` (archived).

Inside `active` the board shows `todo` (no session yet), `progress` (Claude is working) or `waiting` (Claude waits for input). That status follows your session automatically: you never move a task to show that you work or wait. The old state names `todo`, `progress` and `waiting` still work as aliases for `active`.

## When you work on a task

1. Read the task file given in your prompt. The frontmatter has `name` and `project`; the description says what to do.
2. Log meaningful steps with `claudeban log <name> "<what you did or decided>"` (timestamps are added for you). Never edit the frontmatter.
3. **Needing input:** when you need something from the user before you can continue (a question, a decision, credentials, a manual step, test results), log what you need and ask in this session. Do not move the task; the board shows it as waiting while you wait.
4. **Review** means only: "I think this is finished; please check it so it can be committed and pushed." Move there only when all of the following are true: the definition of done is met, there are no open questions, and the relevant checks (build, tests, lint) were run. Log a short summary (what changed, how you verified it, what the user should check), then `claudeban move <name> review`. If you are unsure whether the work is complete, ask instead and keep the task in `active`. Only move a task to `done` through the closing flow below.
5. **Back from review:** when the user wants changes after review, run `claudeban move <name> active` before you continue.
6. Your working directory is the task's `workdir` (a git worktree on a branch named after the task, unless `worktree: false`). Stay in it; the project's main checkout belongs to the user.
   A *scratch task* has no project: `project` is `<claudeban-home>/scratch/<name>/`, `worktree: false`, and there is no git repo or branch. Use that directory freely for notes and files, and skip commit/push/worktree steps unless the user asks for them (for example `git init` in it).
7. Do not commit, push or open PRs unless the task says so.

## Jira

A task that comes from Jira has `jira: <issue URL>` in its frontmatter (for example `https://acme.atlassian.net/browse/ABC-123`). If the field is missing but the name starts with a Jira key, ask the user once for the URL and store it with `claudeban set <name> jira <url>`. Without a `jira` field, skip this section.

Use the Atlassian tools. The URL's hostname is the `cloudId`; use the Atlassian connector that can access that site.

**Status.** Move the issue with `transitionJiraIssue` and `targetStatus` (it reports the status it landed in):
- When you start working on the task (first time in this session): the "in progress" status, usually `In Progress`.
- When you move the task to `review`: a review status (`In Review`, `Review`, `Code Review`) when the workflow has one; otherwise leave it.
- When you move the task to `done`: the done status (`Done`, `Closed`, `Resolved`).
If you cannot tell which status fits, list the transitions and ask the user once. Log the outcome (`claudeban log <name> "jira: status -> In Progress"`). A failed transition is not a reason to stop the task; report it.

**Worklog comment.** The issue has one comment that mirrors the worklog; `claudeban jira-comment <name>` prints its full body (claudeban's own lines such as state changes, sessions and worktrees are left out). Keep it up to date: after you log something, and at the latest before you stop to wait for the user or move the task, update the comment:
1. Run `claudeban jira-comment <name>` and use its output unchanged as `commentBody` (markdown).
2. If `jira_comment` in the frontmatter is empty, this is the first post: show the user the body and ask for confirmation before you post it. Post it with `addOrEditJiraIssueComment` (no `commentId`), then store the returned id: `claudeban set <name> jira_comment <id>`.
3. If `jira_comment` is set, edit that comment (pass `commentId`) with the new full body. No confirmation is needed for these updates.
4. If the comment was deleted in Jira (edit fails as not found), clear the id with `claudeban set <name> jira_comment ""` and post a new one after confirmation.

Write log messages so they make sense to colleagues who read the Jira issue: what changed and why, not internal tool details.

## Closing a task

When the user says the task is finished (e.g. "klaar", "done", "sluit af"), do not act yet. Ask these three questions in one message (use AskUserQuestion when available):

1. Commit and push the code? (Skip for scratch tasks unless they have a repo. If yes: commit with a clear message and push the task branch; confirm the commit message first if unsure.)
2. Remove the worktree? (Skip when `worktree: false`, which includes scratch tasks. The scratch directory is kept.)
3. Close the tmux window?

Then carry out only the confirmed steps, in this order:

1. Commit and push: `git add` the intended files, `git commit`, `git push -u origin <branch>`. Never include secrets. Stop and report if this fails; do not continue to the next steps.
2. Log the outcome (`claudeban log <name> "closed: pushed=<y/n>, worktree=<removed/kept>, window=<closed/kept>"`) and run `claudeban move <name> done`.
3. Remove the worktree from the project directory, not from inside it: `git -C <project> worktree remove <workdir>`. Do not use `--force`; if it refuses because of uncommitted changes, report that instead. Keep the branch.
4. Close the window last, because it ends this session: `tmux kill-window -t "$TMUX_PANE"` (this closes the window you run in: window `Claude: <name>` in the tmux session named after the project, or `scratch` for scratch tasks). Run it as the final command.

Do not do any of these steps before the user has answered.

If you are told the task was moved back to `active`, re-read the worklog for new user input and continue.

## Creating tasks

`claudeban new -n <name> [-p <project-dir>] [-j <jira-url>] [-s drafts|active] [-t "<title>"] -d "<description>"`

- `name`: short id plus a few words of title, such as `ABC-123 fix login redirect`; it must be unique. The board and the tmux window show only the name, so it must tell the user what the task is about. Keep it under ~40 characters and avoid `:` and quotes.
- `project`: the directory the session will run in. Omit `-p` for a scratch task: a session not tied to any project or branch, running in its own directory under `scratch/`. Use this for research, questions, notes or one-off work.
- Git projects get their own worktree and branch automatically; pass `--no-worktree` only when the task must change the main checkout.
- Default state is `drafts`. Use `active` only when the user asks for the task to start right away.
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
4. **Create the draft** with `claudeban new` in state `drafts`, never `active` unless the user says to start it. Make `name` the Jira key (when there is one) followed by a short title, for example `ABC-123 fix login redirect`, so the overview is readable. Pass the issue URL with `-j` so the session can update Jira. The same name is used for `claudeban log` and `claudeban move`; quote it.
5. **Write the description** so it stands alone: goal, context and a link or key to the source, constraints, relevant files, open points, definition of done. Quote requirements from the source instead of paraphrasing them loosely. List unresolved assumptions under "Open points" so the working session asks about them.
6. **Report** the path and a 2-3 line summary. Tell the user which assumptions you made, and that moving it to `active` starts a session.

`claudeban status` lists all tasks.
