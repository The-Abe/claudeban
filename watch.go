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

func winExists(name string) bool {
	out, err := tmux("list-windows", "-t", tmuxSess, "-F", "#{window_name}")
	if err != nil {
		return false
	}
	for _, l := range strings.Split(out, "\n") {
		if l == name {
			return true
		}
	}
	return false
}

func ensureSession() {
	if exec.Command("tmux", "has-session", "-t", tmuxSess).Run() != nil {
		tmux("new-session", "-d", "-s", tmuxSess, "-n", "_claudeban")
	}
}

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
	logTo(f, "ERROR: "+msg+"; not started")
	moveTask(f, "waiting")
	fmt.Fprintf(os.Stderr, "%s: %s\n", msg, f)
}

func startTask(f string) {
	name, project, session := fm(f, "name"), fm(f, "project"), fm(f, "session")
	if st, err := os.Stat(project); name == "" || err != nil || !st.IsDir() {
		fail(f, fmt.Sprintf("invalid frontmatter (name='%s', project='%s')", name, project))
		return
	}
	f, err := moveTask(f, "progress")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	win := winName(project, name)
	ensureSession()
	workdir, err := ensureWorkdir(f, project)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fail(f, "could not create git worktree")
		return
	}
	target := tmuxSess + ":=" + win
	if winExists(win) {
		logTo(f, "resumed in existing tmux window")
		tmux("send-keys", "-t", target, "-l", fmt.Sprintf("This task was moved back to todo/ and then to progress/. Re-read %s (check the worklog for new user input) and continue.", f))
		tmux("send-keys", "-t", target, "Enter")
		return
	}
	var cmd string
	if session != "" {
		cmd = fmt.Sprintf("claude --resume %s %s", shQuote(session),
			shQuote(fmt.Sprintf("Task moved back to progress/. Re-read %s (check the worklog for new user input) and continue.", f)))
		logTo(f, "resumed session "+session)
	} else {
		session = uuid()
		setFM(f, "session", session)
		prompt := fmt.Sprintf("You are working on a claudeban task. Use the claudeban skill. Your task file is %s . Your working directory is %s (a dedicated git worktree when it differs from the project). Read the task file and do the work.", f, workdir)
		cmd = fmt.Sprintf("claude --session-id %s %s", session, shQuote(prompt))
		logTo(f, fmt.Sprintf("started session %s in window %s", session, win))
	}
	if err := openWindow(win, workdir, cmd); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	fmt.Println("started " + win)
}

// openWindow creates the task window: cmd in the top pane, a shell below.
func openWindow(win, workdir, cmd string) error {
	wid, err := tmux("new-window", "-d", "-P", "-F", "#{window_id}", "-t", tmuxSess+":", "-n", win, "-c", workdir, cmd+`; exec "${SHELL:-sh}"`)
	if err != nil {
		return fmt.Errorf("tmux new-window failed: %v", err)
	}
	tmux("set-window-option", "-t", wid, "automatic-rename", "off")
	tmux("split-window", "-d", "-v", "-l", "25%", "-t", wid, "-c", workdir)
	return nil
}

// restoreTask recreates a task's workdir and tmux window and resumes its
// Claude session, without changing the task's state or prompting Claude.
func restoreTask(f string) error {
	name, project, session := fm(f, "name"), fm(f, "project"), fm(f, "session")
	if session == "" {
		return fmt.Errorf("no session yet; move the task to todo to start it")
	}
	if st, err := os.Stat(project); err != nil || !st.IsDir() {
		if !isScratch(project) {
			return fmt.Errorf("project directory missing: %s", project)
		}
		if err := os.MkdirAll(project, 0o755); err != nil {
			return err
		}
	}
	ensureSession()
	workdir, err := ensureWorkdir(f, project)
	if err != nil {
		return err
	}
	win := winName(project, name)
	if err := openWindow(win, workdir, "claude --resume "+shQuote(session)); err != nil {
		return err
	}
	logTo(f, "restored window "+win+" and resumed session "+session)
	return nil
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
	todo := filepath.Join(tasksDir, "todo")
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	if err := w.Add(todo); err != nil {
		return err
	}
	fmt.Println("watching " + todo)
	existing, _ := filepath.Glob(filepath.Join(todo, "*.md"))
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
	cmd.Env = append(os.Environ(), "CLAUDEBAN_HOME="+home, "CLAUDEBAN_SESSION="+tmuxSess)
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
