# Claudeban

A kanban flow for Claude Code sessions, built on tmux, a Go binary and a skill. Tasks are markdown files; the directory they live in is their state.

```
~/.claudeban/tasks/{drafts,todo,progress,waiting,review,done}/<name>.md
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
- Move it to `todo/` (`mv` or `claudeban move rfc-12 todo`). The watcher moves it to `progress/` and opens tmux window `foo:rfc-12` in session `Claude`, running Claude in the project directory.
- If the project is a git repo, the task gets its own worktree in `~/.claudeban/worktrees/<project>/<name>` on a new branch named after the task (the `workdir` field). Both panes run there. Create the task with `--no-worktree` (or set `worktree: false`) to work in the project directory itself. Worktrees are not removed automatically; use `git worktree remove` after merging.
- The session logs to the task file and moves it to `waiting/` or `review/`. You move it to `done/`.
- Move a task from `waiting/` back to `todo/` to resume: the existing window gets a nudge, or `claude --resume <session>` starts if the window is gone.
- `claudeban status` prints everything; `claudeban board` opens an interactive bubbletea board (hjkl/arrows navigate, `H`/`L` move a task to the previous/next state, `enter` jumps to its tmux window, `e` edits the file, `q` quits). Tasks are grouped per project. A marker shows the state of the task's Claude window: `●` busy, `○` waiting for your next prompt, `?` waiting for an approval or answer, none when there is no window (guessed from the pane text). It refreshes every 2 seconds.

Task format: frontmatter (`name`, `project`, `session`, `created`), a description and a timestamped worklog.

## Notes

- Sessions run with normal permissions; approve prompts in their tmux window.
- Task files are not part of this repo; only the tooling is shared.
