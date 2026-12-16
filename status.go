package main

import (
	"regexp"
	"strings"
)

var claudeCmd = regexp.MustCompile(`(^|[\s/'"])claude\s`)

// Window states, as shown in the board.
const (
	winNone   = ""     // no tmux window
	winBusy   = "busy" // Claude is working
	winIdle   = "idle" // Claude waits for the next prompt
	winPrompt = "ask"  // Claude waits for an approval or answer
)

// windowStates returns the state of the Claude pane per task window key.
func windowStates() map[string]string {
	res := map[string]string{}
	out, err := tmux("list-panes", "-a", "-F", "#{session_name}\t#{window_name}\t#{pane_id}\t#{pane_start_command}")
	if err != nil {
		return res
	}
	for _, l := range strings.Split(out, "\n") {
		p := strings.SplitN(l, "\t", 4)
		if len(p) != 4 || !strings.HasPrefix(p[1], "Claude: ") || !claudeCmd.MatchString(p[3]) {
			continue
		}
		screen, err := tmux("capture-pane", "-p", "-t", p[2])
		if err != nil {
			continue
		}
		res[tmuxWin{p[0], p[1]}.key()] = classify(screen)
	}
	return res
}

// classify guesses the Claude Code state from the visible pane text.
func classify(screen string) string {
	s := strings.ToLower(screen)
	switch {
	case strings.Contains(s, "esc to cancel"), strings.Contains(s, "do you want to"), strings.Contains(s, "❯ 1. yes"):
		return winPrompt
	case strings.Contains(s, "esc to interrupt"):
		return winBusy
	}
	return winIdle
}
