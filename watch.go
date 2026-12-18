package main

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
)

func tmux(args ...string) (string, error) {
	out, err := exec.Command("tmux", args...).Output()
	return strings.TrimRight(string(out), "\n"), err
}

// findWindow returns the tmux window id of w, or "". Windows are matched by
// listing them, because names like "Claude: a.b" do not work as targets.
func findWindow(w tmuxWin) string {
	out, err := tmux("list-windows", "-a", "-F", "#{session_name}\t#{window_name}\t#{window_id}")
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(out, "\n") {
		if p := strings.SplitN(l, "\t", 3); len(p) == 3 && (tmuxWin{p[0], p[1]}).key() == w.key() {
			return p[2]
		}
	}
	return ""
}

func winExists(w tmuxWin) bool { return findWindow(w) != "" }

func hasSession(s string) bool { return exec.Command("tmux", "has-session", "-t", "="+s).Run() == nil }

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func isGit(dir string) bool {
	return exec.Command("git", "-C", dir, "rev-parse", "--git-dir").Run() == nil
}

// git runs git in dir; its output is returned in the error instead of being
// printed, so it cannot garble the board.
func git(dir string, args ...string) error {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ensureWorkdir returns the directory the session runs in. Git projects get
// their own worktree (branch = task slug) unless "worktree: false".
func ensureWorkdir(f, project string) (string, error) {
	if d := fm(f, "workdir"); d != "" {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d, nil
		}
	}
	if fm(f, "worktree") == "false" || !isGit(project) {
		return project, nil
	}
	br := slug(fm(f, "name"))
	wt := filepath.Join(home, "worktrees", filepath.Base(project), br)
	if _, err := os.Stat(wt); err != nil {
		if err := os.MkdirAll(filepath.Dir(wt), 0o755); err != nil {
			return "", err
		}
		git(project, "worktree", "prune") // drop registrations of deleted worktrees
		var err error
		if exec.Command("git", "-C", project, "show-ref", "--verify", "--quiet", "refs/heads/"+br).Run() == nil {
			err = git(project, "worktree", "add", wt, br)
		} else {
			err = git(project, "worktree", "add", "-b", br, wt)
		}
		if err != nil {
			return "", err
		}
	}
	if err := setFM(f, "workdir", wt); err != nil {
		return "", err
	}
	logTo(f, fmt.Sprintf("worktree %s (branch %s)", wt, br))
	return wt, nil
}

func fail(f, msg string) {
	logTo(f, "ERROR: "+msg+"; not started, moved back to drafts")
	moveTask(f, "drafts")
	fmt.Fprintf(os.Stderr, "%s: %s\n", msg, f)
}

// startTask starts a Claude session for a new task in active/. Tasks that
// already have a session are left alone; returning tasks go through activate.
func startTask(f string) {
	name, project, session := fm(f, "name"), fm(f, "project"), fm(f, "session")
	if session != "" {
		return
	}
	if st, err := os.Stat(project); name == "" || err != nil || !st.IsDir() {
		fail(f, fmt.Sprintf("invalid frontmatter (name='%s', project='%s')", name, project))
		return
	}
	win := taskWin(project, name)
	workdir, err := ensureWorkdir(f, project)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fail(f, "could not create git worktree")
		return
	}
	if winExists(win) {
		// no logTo here: writing the file would trigger the watcher again
		fmt.Fprintf(os.Stderr, "window %s already exists; not started: %s\n", win, f)
		return
	}
	session = uuid()
	setFM(f, "session", session)
	prompt := fmt.Sprintf("You are working on a claudeban task. Use the claudeban skill. Your task file is %s . Your working directory is %s (a dedicated git worktree when it differs from the project). Read the task file and do the work.", f, workdir)
	cmd := fmt.Sprintf("claude --session-id %s %s", session, shQuote(prompt))
	logTo(f, fmt.Sprintf("started session %s in window %s", session, win))
	if err := openWindow(win, workdir, cmd); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	fmt.Println("started", win)
}

// openWindow creates the task window in its project session (created when
// missing): cmd in the left pane, a shell on the right (50/50).
func openWindow(w tmuxWin, workdir, cmd string) error {
	full := cmd + `; exec "${SHELL:-sh}"`
	var wid string
	var err error
	if hasSession(w.Sess) {
		wid, err = tmux("new-window", "-d", "-P", "-F", "#{window_id}", "-t", "="+w.Sess+":", "-n", w.Name, "-c", workdir, full)
	} else {
		wid, err = tmux("new-session", "-d", "-P", "-F", "#{window_id}", "-s", w.Sess, "-n", w.Name, "-c", workdir, full)
	}
	if err != nil {
		return fmt.Errorf("tmux: could not create window %s: %v", w, err)
	}
	tmux("set-window-option", "-t", wid, "automatic-rename", "off")
	tmux("split-window", "-d", "-h", "-l", "50%", "-t", wid, "-c", workdir)
	return nil
}

// moveTo moves a task to a state and, when it returns to active from another
// state, hands it back to its Claude session.
func moveTo(f, state string) (string, error) {
	from := filepath.Base(filepath.Dir(f))
	dest, err := moveTask(f, state)
	if err != nil || state != "active" || from == "active" {
		return dest, err
	}
	return dest, activate(dest, from)
}

// activate prompts the task's session to continue after the task came back
// to active. Tasks without a session are started by the watcher; a session
// that moves its own task is not prompted.
func activate(f, from string) error {
	session := fm(f, "session")
	win := taskWin(fm(f, "project"), fm(f, "name"))
	if session == "" || inWindow(win) {
		return nil
	}
	prompt := fmt.Sprintf("This task was moved back to active from %s. Re-read %s (check the worklog for new user input) and continue.", from, f)
	if id := findWindow(win); id != "" {
		tmux("send-keys", "-t", id, "-l", prompt)
		tmux("send-keys", "-t", id, "Enter")
		return logTo(f, "prompted session to continue")
	}
	return restoreTask(f, prompt)
}

// inWindow reports whether this process runs inside the given task window.
func inWindow(win tmuxWin) bool {
	pane := os.Getenv("TMUX_PANE")
	if pane == "" {
		return false
	}
	out, err := tmux("display-message", "-p", "-t", pane, "#{session_name}\t#{window_name}")
	return err == nil && out == win.key()
}

// restoreTask recreates a task's workdir and tmux window and resumes its
// Claude session without changing the task's state. A non-empty prompt is
// passed to the resumed session.
func restoreTask(f, prompt string) error {
	name, project, session := fm(f, "name"), fm(f, "project"), fm(f, "session")
	if session == "" {
		return fmt.Errorf("no session yet; move it to active to start it")
	}
	if st, err := os.Stat(project); err != nil || !st.IsDir() {
		if !isScratch(project) {
			return fmt.Errorf("project directory missing: %s", project)
		}
		if err := os.MkdirAll(project, 0o755); err != nil {
			return err
		}
	}
	workdir, err := ensureWorkdir(f, project)
	if err != nil {
		return err
	}
	win := taskWin(project, name)
	cmd := "claude --resume " + shQuote(session)
	if prompt != "" {
		cmd += " " + shQuote(prompt)
	}
	if err := openWindow(win, workdir, cmd); err != nil {
		return err
	}
	logTo(f, fmt.Sprintf("restored window %s and resumed session %s", win, session))
	return nil
}

// migrateLegacyWindows moves task windows from the former shared session
// (named "<project>:<task>") into their project session as "Claude: <task>".
func migrateLegacyWindows() {
	if !hasSession(legacySess) {
		return
	}
	out, err := tmux("list-windows", "-t", "="+legacySess, "-F", "#{window_name}\t#{window_id}")
	if err != nil {
		return
	}
	ids := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if p := strings.SplitN(l, "\t", 2); len(p) == 2 {
			ids[p[0]] = p[1]
		}
	}
	for _, s := range states {
		files, _ := filepath.Glob(filepath.Join(tasksDir, s, "*.md"))
		for _, f := range files {
			project, name := fm(f, "project"), fm(f, "name")
			id, ok := ids[legacyWinName(project, name)]
			if !ok {
				continue
			}
			w := taskWin(project, name)
			if winExists(w) {
				continue
			}
			placeholder := ""
			if !hasSession(w.Sess) {
				// a new session needs a window; drop it after the move
				placeholder, err = tmux("new-session", "-d", "-P", "-F", "#{window_id}", "-s", w.Sess)
				if err != nil {
					continue
				}
			}
			if _, err := tmux("move-window", "-d", "-s", id, "-t", "="+w.Sess+":"); err != nil {
				continue
			}
			tmux("rename-window", "-t", id, w.Name)
			if placeholder != "" {
				tmux("kill-window", "-t", placeholder)
			}
		}
	}
}

func startIfPresent(f string) {
	if strings.HasSuffix(f, ".md") {
		if _, err := os.Stat(f); err == nil {
			startTask(f)
		}
	}
}

func cmdWatch() error {
	if err := initDirs(); err != nil {
		return err
	}
	migrateLegacyWindows()
	dir := filepath.Join(tasksDir, "active")
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	if err := w.Add(dir); err != nil {
		return err
	}
	fmt.Println("watching " + dir)
	existing, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	for _, f := range existing {
		startIfPresent(f)
	}
	pending := map[string]*time.Timer{}
	due := make(chan string)
	for {
		select {
		case ev, ok := <-w.Events:
			if !ok {
				return nil
			}
			if ev.Op&(fsnotify.Create|fsnotify.Write) == 0 {
				continue
			}
			// debounce: let editors finish writing
			f := ev.Name
			if t, ok := pending[f]; ok {
				t.Reset(300 * time.Millisecond)
				continue
			}
			pending[f] = time.AfterFunc(300*time.Millisecond, func() { due <- f })
		case f := <-due:
			delete(pending, f)
			startIfPresent(f)
		case err := <-w.Errors:
			if err != nil {
				return err
			}
		}
	}
}

func pidFile() string { return filepath.Join(home, "watch.pid") }

// watcherPID returns the pid of the running background watcher, or 0.
func watcherPID() int {
	b, err := os.ReadFile(pidFile())
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return 0
	}
	if syscall.Kill(pid, 0) != nil {
		return 0
	}
	if c, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil && !strings.Contains(string(c), "watch") {
		return 0
	}
	return pid
}

// cmdUp starts the watcher as a detached background process.
func cmdUp() error {
	if err := initDirs(); err != nil {
		return err
	}
	if pid := watcherPID(); pid != 0 {
		fmt.Printf("watcher already running (pid %d)\n", pid)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logPath := filepath.Join(home, "watch.log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer lf.Close()
	cmd := exec.Command(exe, "watch")
	cmd.Env = append(os.Environ(), "CLAUDEBAN_HOME="+home, "CLAUDEBAN_SESSION="+legacySess)
	cmd.Stdout, cmd.Stderr = lf, lf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := cmd.Process.Pid
	cmd.Process.Release()
	if err := os.WriteFile(pidFile(), []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Printf("watcher started in background (pid %d, log %s)\n", pid, logPath)
	return nil
}

// cmdDown stops the background watcher.
func cmdDown() error {
	pid := watcherPID()
	if pid == 0 {
		os.Remove(pidFile())
		fmt.Println("watcher not running")
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return err
	}
	os.Remove(pidFile())
	fmt.Printf("watcher stopped (pid %d)\n", pid)
	return nil
}
