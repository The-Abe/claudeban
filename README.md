# Claudeban

A kanban flow for Claude Code sessions, built on tmux, a Go binary and a skill. Tasks are markdown files; the directory they live in is their state. Within `active/`, the board derives `todo` / `progress` / `waiting` from the task's Claude session.

```
~/.claudeban/tasks/{drafts,active,review,done}/<name>.md
```

## Install

Requires `tmux`, `claude` and Go (to build).

```sh
./install.sh      # builds bin/claudeban, symlinks it and the skill, creates the task dirs
claudeban up      # starts the watcher in the background (claudeban down stops it)
```

Set `CLAUDEBAN_HOME` to use another location than `~/.claudeban`.

## Use

- Create a task (or ask Claude to, via the skill): `claudeban new -n rfc-12 -p ~/projects/foo -d "..."`. It lands in `drafts/`.
- Move it to `active/` (`mv` or `claudeban move rfc-12 active`). The watcher starts a session for it in tmux window `Claude: rfc-12` in tmux session `foo` (one session per project, created when missing; scratch tasks use session `scratch`). Windows from the former shared `Claude` session are moved there automatically. Without `-p` the task gets its own scratch directory instead of a project.
- If the project is a git repo, the task gets its own worktree in `~/.claudeban/worktrees/<project>/<name>` on a new branch named after the task (the `workdir` field). Both panes run there. Create the task with `--no-worktree` (or set `worktree: false`) to work in the project directory itself. Worktrees are not removed automatically; use `git worktree remove` after merging.
- The session logs to the task file and moves it to `review/` when it thinks the work is ready to push. You (or the session, after you confirm) move it to `done/`.
- On the board, active tasks show as `todo` (no session yet), `progress` (Claude busy) or `waiting` (Claude idle or asking, or its window is gone).
- Move a task from `review/` back to `active/` to resume: the existing window gets a nudge, or `claude --resume <session>` starts if the window is gone. The old names `todo`, `progress` and `waiting` are accepted as aliases for `active`; old directories are migrated on the next run.
- `claudeban status` prints everything; `claudeban board` opens an interactive bubbletea board (hjkl/arrows navigate, `H`/`L` move a task to the previous/next state, `tab` folds a project, `ctrl+d`/`ctrl+u`/`g`/`G` scroll, `enter` jumps to its tmux window (recreating the worktree and window when they are gone), `n` creates a draft, `e` edits the file, `q` quits). Tasks are grouped per project. A marker shows the state of the task's Claude window: `●` busy, `○` waiting for your next prompt, `?` waiting for an approval or answer, none when there is no window (guessed from the pane text). It refreshes every 2 seconds.

Task format: frontmatter (`name`, `project`, `session`, `created`), a description and a timestamped worklog.

## Notes

- Sessions run with normal permissions; approve prompts in their tmux window.
- Task files are not part of this repo; only the tooling is shared.
