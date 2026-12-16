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

// columns are the board columns. todo, progress and waiting all live in
// active/; the column follows the task's Claude session.
var columns = []string{"drafts", "todo", "progress", "waiting", "review", "done"}

// colDir is the task directory behind board column c.
func colDir(c int) string { return normState(columns[c]) }

// sessionColumn places an active task by the state of its Claude session.
func (m boardModel) sessionColumn(t task) string {
	switch {
	case t.Session == "":
		return "todo"
	case m.wins[winKey(t)] == winBusy:
		return "progress"
	}
	return "waiting"
}

type boardModel struct {
	cols          [][]task
	col, row      int
	width, height int
	msg           string
	wins          map[string]string
	offs          []int           // scroll offset per column, in display lines
	collapsed     map[string]bool // "<column>/<project>" groups folded with tab
	follow        string          // task file to select after the next load
}

type winMsg map[string]string

func pollWindows() tea.Msg { return winMsg(windowStates()) }

func winKey(t task) string { return tmuxWin{sessName(t.Project), "Claude: " + t.Name}.key() }

func tick() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *boardModel) load() {
	prev := m.follow
	if prev == "" && m.cols != nil && m.row < len(m.cols[m.col]) {
		prev = m.cols[m.col][m.row].File
	}
	m.cols = make([][]task, len(columns))
	for c, name := range columns {
		if colDir(c) != "active" {
			m.cols[c] = listTasks(name)
		}
	}
	for _, t := range listTasks("active") {
		for c, name := range columns {
			if name == m.sessionColumn(t) {
				m.cols[c] = append(m.cols[c], t)
			}
		}
	}
	for c := range columns {
		m.cols[c] = sortByDate(m.cols[c])
	}
	if len(m.offs) != len(columns) {
		m.offs = make([]int, len(columns))
	}
	// Keep the selected task selected while it moves; after H/L follow it
	// to its new column.
	for c := range columns {
		if m.follow == "" && c != m.col {
			continue
		}
		for i, t := range m.cols[c] {
			if t.File == prev {
				m.col, m.row = c, i
			}
		}
	}
	m.follow = ""
	if n := len(m.cols[m.col]); m.row >= n {
		m.row = max(n-1, 0)
	}
	m.snap()
	m.scroll()
}

func (m boardModel) isCollapsed(c int, project string) bool {
	return m.collapsed[columns[c]+"/"+project]
}

// visible returns the selectable task indices of column c: every task of an
// open group, and only the first task of a collapsed group (which stands for
// the group's subheader).
func (m boardModel) visible(c int) []int {
	var v []int
	for i, t := range m.cols[c] {
		if !m.isCollapsed(c, t.Project) || i == 0 || m.cols[c][i-1].Project != t.Project {
			v = append(v, i)
		}
	}
	return v
}

// snap moves the selection onto the first task of its group when that group
// is collapsed.
func (m *boardModel) snap() {
	ts := m.cols[m.col]
	if m.row >= len(ts) || !m.isCollapsed(m.col, ts[m.row].Project) {
		return
	}
	for m.row > 0 && ts[m.row-1].Project == ts[m.row].Project {
		m.row--
	}
}

// moveSel moves the selection d steps through the visible rows, clamped.
func (m *boardModel) moveSel(d int) {
	v := m.visible(m.col)
	if len(v) == 0 {
		return
	}
	pos := 0
	for i, r := range v {
		if r == m.row {
			pos = i
		}
	}
	m.row = v[max(min(pos+d, len(v)-1), 0)]
}

// sortByDate orders tasks newest first, keeping each project together; the
// project with the most recent task comes first.
func sortByDate(ts []task) []task {
	newest := map[string]time.Time{}
	for _, t := range ts {
		if t.Mod.After(newest[t.Project]) {
			newest[t.Project] = t.Mod
		}
	}
	sort.SliceStable(ts, func(a, b int) bool {
		pa, pb := ts[a].Project, ts[b].Project
		if pa != pb {
			if !newest[pa].Equal(newest[pb]) {
				return newest[pa].After(newest[pb])
			}
			return pa < pb
		}
		if !ts[a].Mod.Equal(ts[b].Mod) {
			return ts[a].Mod.After(ts[b].Mod)
		}
		return ts[a].Name < ts[b].Name
	})
	return ts
}

// line is one display row of a column: a project subheader or a task.
type line struct {
	text    string
	sub     bool
	task    task
	taskRow int // index into the column's tasks, -1 for subheaders
}

// colLines builds the display rows of column c and returns the index of the
// selected task's row (0 when c is not the selected column).
func (m boardModel) colLines(c int) ([]line, int) {
	var ls []line
	sel, prev := 0, ""
	for i, t := range m.cols[c] {
		closed := m.isCollapsed(c, t.Project)
		if i == 0 || t.Project != prev {
			n := 0
			for _, u := range m.cols[c][i:] {
				if u.Project != t.Project {
					break
				}
				n++
			}
			head := " ▾ " + t.Project
			if closed {
				head = " ▸ " + t.Project + " (" + itoa(n) + ")"
			}
			if c == m.col && i == m.row && closed {
				sel = len(ls)
			}
			ls = append(ls, line{text: head, sub: true, taskRow: -1})
			prev = t.Project
		}
		if closed {
			continue
		}
		if c == m.col && i == m.row {
			sel = len(ls)
		}
		ls = append(ls, line{text: t.Name, task: t, taskRow: i})
	}
	return ls, sel
}

func (m boardModel) avail() int { return max(m.height-2, 1) }

// scroll keeps the selected row of the current column visible (with its
// project subheader when possible) and clamps every column's offset.
func (m *boardModel) scroll() {
	for c := range columns {
		ls, sel := m.colLines(c)
		o := m.offs[c]
		if c == m.col {
			top := sel
			if sel > 0 && !ls[sel].sub {
				top = sel - 1
			}
			if top < o {
				o = max(top, 0)
			}
			if sel >= o+m.avail() {
				o = sel - m.avail() + 1
			}
		}
		m.offs[c] = max(min(o, len(ls)-m.avail()), 0)
	}
}

// selected returns the selected task; false when there is none or when the
// selection is a collapsed group.
func (m boardModel) selected() (task, bool) {
	if m.row < len(m.cols[m.col]) && !m.isCollapsed(m.col, m.cols[m.col][m.row].Project) {
		return m.cols[m.col][m.row], true
	}
	return task{}, false
}

func (m boardModel) Init() tea.Cmd { return tea.Batch(tick(), pollWindows) }

func (m boardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scroll()
	case tickMsg:
		m.load()
		return m, tea.Batch(tick(), pollWindows)
	case winMsg:
		m.wins = msg
		m.load()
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
			if m.col < len(columns)-1 {
				m.col++
			}
		case "j", "down":
			m.moveSel(1)
		case "k", "up":
			m.moveSel(-1)
		case "ctrl+d", "pgdown":
			m.moveSel(m.avail() / 2)
		case "ctrl+u", "pgup":
			m.moveSel(-m.avail() / 2)
		case "g", "home":
			m.moveSel(-len(m.cols[m.col]))
		case "G", "end":
			m.moveSel(len(m.cols[m.col]))
		case "tab":
			if m.row < len(m.cols[m.col]) {
				k := columns[m.col] + "/" + m.cols[m.col][m.row].Project
				if m.collapsed == nil {
					m.collapsed = map[string]bool{}
				}
				m.collapsed[k] = !m.collapsed[k]
			}
		case "H", "L":
			nc := m.col - 1
			if msg.String() == "L" {
				nc = m.col + 1
			}
			if ok && nc >= 0 && nc < len(columns) {
				if colDir(nc) == colDir(m.col) {
					m.msg = "todo/progress/waiting follow the Claude session"
				} else if dest, err := moveTo(sel.File, colDir(nc)); err != nil {
					m.msg = err.Error()
				} else {
					m.follow = dest
				}
			}
		case "n":
			project := ""
			if ok {
				project = fm(sel.File, "project")
			}
			if isScratch(project) {
				project = ""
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
				win := taskWin(fm(sel.File, "project"), fm(sel.File, "name"))
				if !winExists(win) {
					if err := restoreTask(sel.File, ""); err != nil {
						m.msg = err.Error()
						break
					}
				}
				tmux("select-window", "-t", findWindow(win))
				if os.Getenv("TMUX") != "" {
					tmux("switch-client", "-t", "="+win.Sess)
				} else {
					m.msg = "window selected; attach: tmux attach -t " + win.Sess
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
	n := len(columns)
	w := m.width / n
	cell := func(s string) string { return fit(s, w) }
	var heads []string
	avail := m.avail()
	lines := make([][]line, n)
	sel := 0
	for c := range columns {
		ls, s := m.colLines(c)
		lines[c] = ls
		if c == m.col {
			sel = s
		}
	}
	for i, s := range columns {
		mark := ""
		if m.offs[i] > 0 {
			mark += " ↑"
		}
		if m.offs[i]+avail < len(lines[i]) {
			mark += " ↓"
		}
		h := cell(" " + s + " " + itoa(len(m.cols[i])) + mark)
		if i == m.col {
			h = headSel.Render(h)
		} else {
			h = headStyle.Render(h)
		}
		heads = append(heads, h)
	}
	out := lipgloss.JoinHorizontal(lipgloss.Top, heads...) + "\n"
	for r := 0; r < avail; r++ {
		var cells []string
		for c := range columns {
			text, st := "", lipgloss.NewStyle()
			if i := r + m.offs[c]; i < len(lines[c]) {
				l := lines[c][i]
				text = l.text
				if !l.sub && columns[c] == "done" {
					text = dated(l.text, l.task.Mod, w-4)
				}
				isSel := c == m.col && i == sel && len(m.cols[c]) > 0
				switch {
				case l.sub && isSel:
					st = rowSel
				case l.sub:
					st = subStyle
				case isSel:
					st = rowSel
					text = "  " + m.icon(l.task) + " " + text
				default:
					cells = append(cells, "  "+m.iconStyled(l.task)+fit(" "+text, w-3))
					continue
				}
			}
			cells = append(cells, st.Render(cell(text)))
		}
		out += lipgloss.JoinHorizontal(lipgloss.Top, cells...) + "\n"
	}
	bar := " ←↑↓→/hjkl move  ^u/^d g/G scroll  tab: fold project  H/L: task to prev/next state  enter: go to window (restores it)  n: new draft  e: edit  q: quit  " + m.msg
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

// dated right-aligns a short date after name within w columns.
func dated(name string, t time.Time, w int) string {
	d := t.Format("01-02")
	if t.Year() != time.Now().Year() {
		d = t.Format("2006-01-02")
	}
	return fit(name, max(w-len(d)-1, 0)) + " " + d
}

func itoa(n int) string { return strconv.Itoa(n) }

func cmdBoard() error {
	if err := initDirs(); err != nil {
		return err
	}
	migrateLegacyWindows()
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
