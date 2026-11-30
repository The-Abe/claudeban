package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type tickMsg time.Time

type boardModel struct {
	cols          [][]task
	col, row      int
	width, height int
	msg           string
}

func tick() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *boardModel) load() {
	m.cols = make([][]task, len(states))
	for i, s := range states {
		m.cols[i] = listTasks(s)
	}
	if n := len(m.cols[m.col]); m.row >= n {
		m.row = max(n-1, 0)
	}
}

func (m boardModel) selected() (task, bool) {
	if m.row < len(m.cols[m.col]) {
		return m.cols[m.col][m.row], true
	}
	return task{}, false
}

func (m boardModel) Init() tea.Cmd { return tick() }

func (m boardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		m.load()
		return m, tick()
	case tea.KeyMsg:
		m.msg = ""
		sel, ok := m.selected()
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "h", "left":
			if m.col > 0 {
				m.col--
			}
		case "l", "right":
			if m.col < len(states)-1 {
				m.col++
			}
		case "j", "down":
			if m.row < len(m.cols[m.col])-1 {
				m.row++
			}
		case "k", "up":
			if m.row > 0 {
				m.row--
			}
		case "H", "L":
			nc := m.col - 1
			if msg.String() == "L" {
				nc = m.col + 1
			}
			if ok && nc >= 0 && nc < len(states) {
				if _, err := moveTask(sel.File, states[nc]); err != nil {
					m.msg = err.Error()
				} else {
					m.col, m.row = nc, 0
				}
			}
		case "e":
			if ok {
				ed := envOr("EDITOR", "nvim")
				return m, tea.ExecProcess(exec.Command(ed, sel.File), func(error) tea.Msg { return tickMsg(time.Now()) })
			}
		case "enter":
			if ok {
				win := filepath.Base(fm(sel.File, "project")) + ":" + fm(sel.File, "name")
				if !winExists(win) {
					m.msg = "no window for this task"
				} else {
					tmux("select-window", "-t", tmuxSess+":="+win)
					if os.Getenv("TMUX") != "" {
						tmux("switch-client", "-t", tmuxSess)
					} else {
						m.msg = "window selected; attach: tmux attach -t " + tmuxSess
					}
				}
			}
		}
		m.load()
	}
	return m, nil
}

var (
	headStyle = lipgloss.NewStyle().Bold(true)
	headSel   = headStyle.Reverse(true)
	rowSel    = lipgloss.NewStyle().Reverse(true)
	barStyle  = lipgloss.NewStyle().Reverse(true)
)

func (m boardModel) View() string {
	if m.width == 0 {
		return ""
	}
	n := len(states)
	w := m.width / n
	cell := func(s string) string {
		return lipgloss.NewStyle().Width(w).MaxWidth(w).Render(s)
	}
	var heads []string
	for i, s := range states {
		h := cell(" " + s + " (" + itoa(len(m.cols[i])) + ")")
		if i == m.col {
			h = headSel.Render(h)
		} else {
			h = headStyle.Render(h)
		}
		heads = append(heads, h)
	}
	out := lipgloss.JoinHorizontal(lipgloss.Top, heads...) + "\n"
	for r := 0; r < m.height-3; r++ {
		var cells []string
		for c := range states {
			text := ""
			if r < len(m.cols[c]) {
				t := m.cols[c][r]
				text = " " + t.Name + " (" + t.Project + ")"
			}
			s := cell(text)
			if c == m.col && r == m.row && text != "" {
				s = rowSel.Render(s)
			}
			cells = append(cells, s)
		}
		out += lipgloss.JoinHorizontal(lipgloss.Top, cells...) + "\n"
	}
	bar := " ←↑↓→/hjkl move  H/L: task to prev/next state  enter: go to window  e: edit  q: quit  " + m.msg
	return out + barStyle.Width(m.width).MaxWidth(m.width).Render(bar)
}

func itoa(n int) string { return strconv.Itoa(n) }

func cmdBoard() error {
	if err := initDirs(); err != nil {
		return err
	}
	m := boardModel{}
	m.load()
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}
