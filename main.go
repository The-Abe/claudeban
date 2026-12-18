// claudeban: a kanban-style task flow on top of tmux and Claude Code.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const usage = `usage: claudeban <command>
  init                          create the tasks directories
  new -n NAME [-p DIR] [-j JIRA_URL] [-s STATE] [-t TITLE] [-d DESC] [--no-worktree]   create a task (no -p: scratch dir; default state: drafts; description may come from stdin)
  log <task> <message>          append a timestamped worklog entry
  set <task> <key> <value>      set a frontmatter field (jira, jira_comment)
  jira-comment <task>           print the worklog for the Jira comment (claudeban's own lines left out)
  move <task> <state>           move a task (drafts active review done)
  status                        list all tasks per state
  watch                         watch active/ and start Claude sessions for new tasks (foreground)
  board                         interactive board (hjkl, H/L move task, enter jump to window, e edit, n new draft, q quit)
  up                            run the watcher in the background (log: ~/.claudeban/watch.log)
  down                          stop the background watcher
tmux: one session per project (scratch tasks: "scratch"), one window "Claude: <task>" per task
env: CLAUDEBAN_HOME (default ~/.claudeban), CLAUDEBAN_SESSION (former shared session to migrate windows from; default Claude)
`

func die(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "claudeban: "+format+"\n", a...)
	os.Exit(1)
}

func check(err error) {
	if err != nil {
		die("%v", err)
	}
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Print(usage)
		return
	}
	rest := args[1:]
	switch args[0] {
	case "init":
		check(initDirs())
		fmt.Println(tasksDir)
	case "new":
		cmdNew(rest)
	case "log":
		if len(rest) < 2 {
			die("usage: claudeban log <task> <message>")
		}
		f, err := findTask(rest[0])
		check(err)
		check(logTo(f, strings.Join(rest[1:], " ")))
	case "set":
		if len(rest) != 3 {
			die("usage: claudeban set <task> <key> <value>")
		}
		if !settable[rest[1]] {
			die("key '%s' cannot be set (allowed: jira, jira_comment)", rest[1])
		}
		f, err := findTask(rest[0])
		check(err)
		check(setFM(f, rest[1], rest[2]))
	case "jira-comment":
		if len(rest) != 1 {
			die("usage: claudeban jira-comment <task>")
		}
		f, err := findTask(rest[0])
		check(err)
		fmt.Print(jiraComment(f))
	case "move":
		if len(rest) != 2 {
			die("usage: claudeban move <task> <state>")
		}
		state := normState(rest[1])
		if !validState(state) {
			die("invalid state '%s' (one of: %s)", rest[1], strings.Join(states, " "))
		}
		f, err := findTask(rest[0])
		check(err)
		dest, err := moveTo(f, state)
		check(err)
		fmt.Println(dest)
	case "status":
		check(initDirs())
		for _, s := range states {
			fmt.Println("== " + s)
			for _, t := range listTasks(s) {
				fmt.Printf("   %s  (%s)\n", t.Name, t.Project)
			}
		}
	case "watch":
		check(cmdWatch())
	case "up":
		check(cmdUp())
	case "down":
		check(cmdDown())
	case "board":
		check(cmdBoard())
	default:
		fmt.Print(usage)
	}
}

func cmdNew(args []string) {
	var name, project, desc, title, jira string
	state, worktree := "drafts", "auto"
	for i := 0; i < len(args); i++ {
		next := func() string {
			if i+1 >= len(args) {
				die("missing value for %s", args[i])
			}
			i++
			return args[i]
		}
		switch args[i] {
		case "-n", "--name":
			name = next()
		case "-p", "--project":
			project = next()
		case "-s", "--state":
			state = normState(next())
		case "-j", "--jira":
			jira = next()
		case "-t", "--title":
			title = next()
		case "-d", "--description":
			desc = next()
		case "--no-worktree":
			worktree = "false"
		default:
			die("unknown option: %s", args[i])
		}
	}
	if name == "" {
		die("usage: claudeban new -n NAME [-p PROJECT_DIR] [-j JIRA_URL] [-s STATE] [-t TITLE] [-d DESCRIPTION] [--no-worktree]")
	}
	if !validState(state) {
		die("invalid state '%s'", state)
	}
	var err error
	if project != "" {
		if strings.HasPrefix(project, "~") {
			project = os.Getenv("HOME") + project[1:]
		}
		project, err = filepath.Abs(project)
		check(err)
		if st, err := os.Stat(project); err != nil || !st.IsDir() {
			die("project directory does not exist: %s", project)
		}
	}
	if desc == "" {
		if st, _ := os.Stdin.Stat(); st.Mode()&os.ModeCharDevice != 0 {
			die("no description given (-d or stdin)")
		}
		b, err := io.ReadAll(os.Stdin)
		check(err)
		desc = strings.TrimRight(string(b), "\n")
	}
	f, err := createTask(name, project, title, desc, state, worktree)
	check(err)
	if jira != "" {
		check(setFM(f, "jira", jira))
	}
	fmt.Println(f)
}

// createTask writes a new task file in the given state and returns its path.
// An empty project gives the task its own scratch directory (no git, no worktree).
func createTask(name, project, title, desc, state, worktree string) (string, error) {
	if err := initDirs(); err != nil {
		return "", err
	}
	sl := slug(name)
	if project == "" {
		project = filepath.Join(scratchDir, sl)
		if err := os.MkdirAll(project, 0o755); err != nil {
			return "", err
		}
		worktree = "false"
	}
	for _, s := range states {
		if _, err := os.Stat(filepath.Join(tasksDir, s, sl+".md")); err == nil {
			return "", fmt.Errorf("task already exists in %s", s)
		}
	}
	if title == "" {
		title = name
	}
	ts := now()
	body := fmt.Sprintf(`---
name: %s
project: %s
worktree: %s
workdir:
session:
created: %s
---

# %s

## Description

%s

## Worklog

- %s: created in %s
`, name, project, worktree, ts, title, desc, ts, state)
	f := filepath.Join(tasksDir, state, sl+".md")
	return f, os.WriteFile(f, []byte(body), 0o644)
}
