package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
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
	wins          map[string]string
}

type winMsg map[string]string

func pollWindows() tea.Msg { return winMsg(windowStates()) }

func winKey(t task) string { return t.Project + ":" + t.Name }

func tick() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *boardModel) load() {
	m.cols = make([][]task, len(states))
	for i, s := range states {
		ts := listTasks(s)
		sort.SliceStable(ts, func(a, b int) bool {
			if ts[a].Project != ts[b].Project {
				return ts[a].Project < ts[b].Project
			}
			return ts[a].Name < ts[b].Name
		})
		m.cols[i] = ts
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

func (m boardModel) Init() tea.Cmd { return tea.Batch(tick(), pollWindows) }

func (m boardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		m.load()
		return m, tea.Batch(tick(), pollWindows)
	case winMsg:
		m.wins = msg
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
		case "n":
			project := ""
			if ok {
				project = fm(sel.File, "project")
			}
			if project == "" {
				project, _ = os.Getwd()
			}
			name := "new-draft-" + itoa(int(time.Now().Unix()))
			f, err := createTask(name, project, "", "", "drafts", "true")
			if err != nil {
				m.msg = err.Error()
				break
			}
			orig, _ := os.ReadFile(f)
			ed := envOr("EDITOR", "nvim")
			return m, tea.ExecProcess(exec.Command(ed, f), func(error) tea.Msg {
				finishNew(f, orig)
				return tickMsg(time.Now())
			})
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
	headStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("8"))
	headSel   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("4"))
	rowSel    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("3"))
	subStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	barStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("7")).Background(lipgloss.Color("8"))
)

func (m boardModel) View() string {
	if m.width == 0 {
		return ""
	}
	n := len(states)
	w := m.width / n
	cell := func(s string) string { return fit(s, w) }
	var heads []string
	for i, s := range states {
		h := cell(" " + s + " " + itoa(len(m.cols[i])))
		if i == m.col {
			h = headSel.Render(h)
		} else {
			h = headStyle.Render(h)
		}
		heads = append(heads, h)
	}
	// Build display lines per column: a subheader per project, tasks below it.
	type line struct {
		text    string
		sub     bool
		task    task
		taskRow int // index into the column's tasks, -1 for subheaders
	}
	lines := make([][]line, n)
	selLine := 0
	for c := range states {
		prev := ""
		for i, t := range m.cols[c] {
			if i == 0 || t.Project != prev {
				lines[c] = append(lines[c], line{text: " " + t.Project, sub: true, taskRow: -1})
				prev = t.Project
			}
			if c == m.col && i == m.row {
				selLine = len(lines[c])
			}
			lines[c] = append(lines[c], line{text: t.Name, task: t, taskRow: i})
		}
	}
	avail := max(m.height-2, 1)
	offset := 0
	if selLine >= avail {
		offset = selLine - avail + 1
	}
	out := lipgloss.JoinHorizontal(lipgloss.Top, heads...) + "\n"
	for r := 0; r < avail; r++ {
		var cells []string
		for c := range states {
			text, st := "", lipgloss.NewStyle()
			if i := r + offset; i < len(lines[c]) {
				l := lines[c][i]
				text = l.text
				switch {
				case l.sub:
					st = subStyle
				case c == m.col && l.taskRow == m.row:
					st = rowSel
					text = "  " + m.icon(l.task) + " " + l.text
				default:
					cells = append(cells, "  "+m.iconStyled(l.task)+fit(" "+l.text, w-3))
					continue
				}
			}
			cells = append(cells, st.Render(cell(text)))
		}
		out += lipgloss.JoinHorizontal(lipgloss.Top, cells...) + "\n"
	}
	bar := " ←↑↓→/hjkl move  H/L: task to prev/next state  enter: go to window  n: new draft  e: edit  q: quit  " + m.msg
	return out + barStyle.Render(fit(bar, m.width))
}

// finishNew cleans up after editing a fresh draft: it removes the file when
// left untouched and renames it when the name in the frontmatter changed.
func finishNew(f string, orig []byte) {
	b, err := os.ReadFile(f)
	if err != nil {
		return
	}
	if string(b) == string(orig) {
		os.Remove(f)
		return
	}
	dest := filepath.Join(filepath.Dir(f), slug(fmGet(string(b), "name"))+".md")
	if dest == f || slug(fmGet(string(b), "name")) == "" {
		return
	}
	if _, err := os.Stat(dest); err == nil {
		return
	}
	os.Rename(f, dest)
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

// fit truncates or pads s to exactly w columns (no wrapping).
func fit(s string, w int) string {
	w = max(w, 0)
	r := []rune(s)
	if len(r) > w {
		r = r[:w]
	}
	return string(r) + strings.Repeat(" ", w-len(r))
}

var winIcons = map[string]string{winBusy: "●", winIdle: "○", winPrompt: "?"}

var winStyles = map[string]lipgloss.Style{
	winBusy:   lipgloss.NewStyle().Foreground(lipgloss.Color("2")),
	winIdle:   lipgloss.NewStyle().Foreground(lipgloss.Color("6")),
	winPrompt: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3")),
}

// icon is the plain window-state marker, a space when the task has no window.
func (m boardModel) icon(t task) string {
	if i, ok := winIcons[m.wins[winKey(t)]]; ok {
		return i
	}
	return " "
}

func (m boardModel) iconStyled(t task) string {
	st := m.wins[winKey(t)]
	if i, ok := winIcons[st]; ok {
		return winStyles[st].Render(i)
	}
	return " "
}
