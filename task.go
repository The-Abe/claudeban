package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// states are the task directories. Within "active" the board derives
// todo/progress/waiting from the Claude session.
var states = []string{"drafts", "active", "review", "done"}

// legacyStates are former directories, now merged into "active".
var legacyStates = []string{"todo", "progress", "waiting"}

var (
	home       = envOr("CLAUDEBAN_HOME", filepath.Join(os.Getenv("HOME"), ".claudeban"))
	tasksDir   = filepath.Join(home, "tasks")
	scratchDir = filepath.Join(home, "scratch")
	legacySess = envOr("CLAUDEBAN_SESSION", "Claude") // former shared tmux session
	slugRe     = regexp.MustCompile(`[^A-Za-z0-9._-]`)
	errNoTask  = fmt.Errorf("task not found")
)

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func now() string { return time.Now().Format("2006-01-02 15:04:05") }

func slug(s string) string {
	return strings.Trim(slugRe.ReplaceAllString(s, "-"), "-")
}

// normState maps legacy state names onto their current directory.
func normState(s string) string {
	for _, x := range legacyStates {
		if x == s {
			return "active"
		}
	}
	return s
}

func validState(s string) bool {
	for _, x := range states {
		if x == s {
			return true
		}
	}
	return false
}

func initDirs() error {
	for _, s := range states {
		if err := os.MkdirAll(filepath.Join(tasksDir, s), 0o755); err != nil {
			return err
		}
	}
	// Migrate tasks from the legacy directories into active/.
	for _, s := range legacyStates {
		dir := filepath.Join(tasksDir, s)
		files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
		for _, f := range files {
			dest := filepath.Join(tasksDir, "active", filepath.Base(f))
			if _, err := os.Stat(dest); err == nil {
				continue
			}
			if err := os.Rename(f, dest); err != nil {
				return err
			}
		}
		os.Remove(dir) // only succeeds when empty
	}
	return nil
}

func findTask(q string) (string, error) {
	if st, err := os.Stat(q); err == nil && st.Mode().IsRegular() {
		return filepath.Abs(q)
	}
	q = slug(strings.TrimSuffix(q, ".md"))
	for _, s := range states {
		f := filepath.Join(tasksDir, s, q+".md")
		if _, err := os.Stat(f); err == nil {
			return f, nil
		}
	}
	return "", fmt.Errorf("task not found: %s", q)
}

// fmRange returns the line index of the opening and closing "---", or -1.
func fmRange(lines []string) (int, int) {
	if len(lines) == 0 || lines[0] != "---" {
		return -1, -1
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			return 0, i
		}
	}
	return 0, -1
}

func fmGet(content, key string) string {
	lines := strings.Split(content, "\n")
	a, b := fmRange(lines)
	if a < 0 {
		return ""
	}
	end := b
	if end < 0 {
		end = len(lines)
	}
	for _, l := range lines[1:end] {
		if strings.HasPrefix(l, key+":") {
			return strings.TrimLeft(l[len(key)+1:], " \t")
		}
	}
	return ""
}

func fm(file, key string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return fmGet(string(b), key)
}

func setFM(file, key, val string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	lines := strings.Split(string(b), "\n")
	_, end := fmRange(lines)
	if end < 0 {
		return fmt.Errorf("%s: no frontmatter", file)
	}
	out := make([]string, 0, len(lines)+1)
	done := false
	for i, l := range lines {
		switch {
		case i > 0 && i < end && strings.HasPrefix(l, key+":"):
			out = append(out, key+": "+val)
			done = true
		case i == end && !done:
			out = append(out, key+": "+val, l)
			done = true
		default:
			out = append(out, l)
		}
	}
	return os.WriteFile(file, []byte(strings.Join(out, "\n")), 0o644)
}

func logTo(file, msg string) error {
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "- %s: %s\n", now(), msg)
	return err
}

// moveTask moves the task file to a state dir and returns the new path.
func moveTask(file, state string) (string, error) {
	dest := filepath.Join(tasksDir, state, filepath.Base(file))
	if file == dest {
		return dest, nil
	}
	if err := logTo(file, "moved to "+state); err != nil {
		return "", err
	}
	if err := os.Rename(file, dest); err != nil {
		return "", err
	}
	return dest, nil
}

type task struct {
	File, Name, Project, Session string
	Mod                          time.Time // last change of the task file (log, move, edit)
}

func listTasks(state string) []task {
	files, _ := filepath.Glob(filepath.Join(tasksDir, state, "*.md"))
	var ts []task
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		c := string(b)
		var mod time.Time
		if st, err := os.Stat(f); err == nil {
			mod = st.ModTime()
		}
		ts = append(ts, task{f, fmGet(c, "name"), projectLabel(fmGet(c, "project")), fmGet(c, "session"), mod})
	}
	return ts
}

// isScratch reports whether project is a per-task scratch directory.
func isScratch(project string) bool {
	return filepath.Dir(project) == scratchDir
}

// tmuxWin identifies a task window: one tmux session per project (scratch
// tasks share "scratch"), one window "Claude: <name>" per task.
type tmuxWin struct{ Sess, Name string }

func (w tmuxWin) key() string    { return w.Sess + "\t" + w.Name }
func (w tmuxWin) String() string { return w.Sess + ": " + w.Name }

// sessName turns a project label into a valid tmux session name.
func sessName(label string) string { return strings.NewReplacer(".", "_", ":", "_").Replace(label) }

func taskWin(project, name string) tmuxWin {
	return tmuxWin{sessName(projectLabel(project)), "Claude: " + name}
}

// legacyWinName is the window name used in the former shared session.
func legacyWinName(project, name string) string {
	if isScratch(project) {
		return "scratch:" + name
	}
	return filepath.Base(project) + ":" + name
}

// projectLabel is the board subheader for a task's project directory.
func projectLabel(project string) string {
	if isScratch(project) {
		return "scratch"
	}
	return filepath.Base(project)
}

// settable are the frontmatter keys that "claudeban set" may change.
var settable = map[string]bool{"jira": true, "jira_comment": true}

// systemLog matches worklog entries written by claudeban itself (state
// changes, sessions, windows, worktrees); they stay out of the Jira comment.
var systemLog = regexp.MustCompile(`^(created in |moved to |worktree |started session |resumed session |resumed in existing tmux window|restored window |prompted session |ERROR: .*not started)`)

var logEntry = regexp.MustCompile(`^- (\d{4}-\d{2}-\d{2} \d{2}:\d{2}):\d{2}: (.*)$`)

// jiraComment renders the task's worklog for its Jira comment: one bullet per
// entry, minus claudeban's own entries.
func jiraComment(file string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	_, log, _ := strings.Cut(string(b), "\n## Worklog\n")
	var out []string
	keep := false
	for _, l := range strings.Split(log, "\n") {
		if m := logEntry.FindStringSubmatch(l); m != nil {
			keep = !systemLog.MatchString(m[2])
			if keep {
				out = append(out, "- "+m[1]+": "+m[2])
			}
		} else if keep && strings.TrimSpace(l) != "" {
			out = append(out, "  "+l) // continuation of a multi-line entry
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "**Claudeban worklog** (updated automatically)\n\n" + strings.Join(out, "\n") + "\n"
}
