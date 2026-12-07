package app

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/robertocjunior/sentinel/internal/auth"
	"github.com/robertocjunior/sentinel/internal/deps"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/ui"
)

type depOption struct {
	MonitoredID int64
	ServerLabel string
	ServiceName string
}

func (o depOption) Label() string {
	return fmt.Sprintf("%s / %s", o.ServerLabel, o.ServiceName)
}

type depsSubMode int

const (
	depsList depsSubMode = iota
	depsCreate
)

type depsState struct {
	sub       depsSubMode
	rules     []store.DependencyRecord
	options   []depOption
	cursor    int
	statusMsg string
	statusErr bool

	// Create form state
	srcIdx  int
	ruleIdx int
	tgtIdx  int
}

func (m Model) openDeps() Model {
	if !m.principal.Can(auth.PermConfigDependencies) {
		m.statusMsg = i18n.T("auth.err.denied")
		m.statusIsErr = true
		return m
	}
	m.mode = viewDeps
	m.deps = depsState{sub: depsList}
	m.deps.reload(m.store)
	return m
}

func (d *depsState) reload(st *store.Store) {
	d.rules, _ = st.ListDependencies()
	srvs, _ := st.ListServers()
	srvLabel := map[int64]string{}
	for _, s := range srvs {
		srvLabel[s.ID] = s.DisplayLabel()
	}
	mons, _ := st.ListAllMonitored()
	opts := make([]depOption, 0, len(mons))
	for _, ms := range mons {
		opts = append(opts, depOption{
			MonitoredID: ms.ID,
			ServerLabel: srvLabel[ms.ServerID],
			ServiceName: ms.ServiceName,
		})
	}
	d.options = opts
	d.clampCursor()
}

func (d *depsState) clampCursor() {
	if len(d.rules) == 0 {
		d.cursor = 0
		return
	}
	if d.cursor >= len(d.rules) {
		d.cursor = len(d.rules) - 1
	}
	if d.cursor < 0 {
		d.cursor = 0
	}
}

func (m *Model) startCreateDep() {
	if len(m.deps.options) < 2 {
		m.deps.statusMsg = i18n.T("deps.err.need_two")
		m.deps.statusErr = true
		return
	}
	m.deps.sub = depsCreate
	m.deps.srcIdx = 0
	m.deps.ruleIdx = 0
	m.deps.tgtIdx = 1
	m.deps.statusMsg = ""
	m.deps.statusErr = false
}

func (m Model) saveNewDep() Model {
	if len(m.deps.options) < 2 {
		return m
	}
	src := m.deps.options[m.deps.srcIdx]
	tgt := m.deps.options[m.deps.tgtIdx]
	rule := store.AllRuleTypes[m.deps.ruleIdx]

	if src.MonitoredID == tgt.MonitoredID {
		m.deps.statusMsg = i18n.T("deps.err.self")
		m.deps.statusErr = true
		return m
	}
	if deps.HasCycle(m.deps.rules, src.MonitoredID, tgt.MonitoredID, rule) {
		m.deps.statusMsg = i18n.T("deps.err.cycle")
		m.deps.statusErr = true
		return m
	}
	if _, err := m.store.AddDependency(src.MonitoredID, tgt.MonitoredID, rule); err != nil {
		m.deps.statusMsg = ui.Sanitize(err.Error())
		m.deps.statusErr = true
		return m
	}

	m.deps.sub = depsList
	m.deps.reload(m.store)
	m.deps.statusMsg = i18n.T("deps.saved")
	m.deps.statusErr = false
	return m
}

func (m Model) deleteSelectedDep() Model {
	if m.deps.cursor < 0 || m.deps.cursor >= len(m.deps.rules) {
		return m
	}
	r := m.deps.rules[m.deps.cursor]
	if err := m.store.DeleteDependency(r.ID); err != nil {
		m.deps.statusMsg = ui.Sanitize(err.Error())
		m.deps.statusErr = true
		return m
	}
	m.deps.reload(m.store)
	m.deps.statusMsg = i18n.T("deps.deleted")
	m.deps.statusErr = false
	return m
}

func (m Model) updateDepsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.deps.sub == depsCreate {
		switch msg.String() {
		case "esc":
			m.deps.sub = depsList
		case "ctrl+s", "enter":
			return m.saveNewDep(), nil
		case "1":
			m.deps.ruleIdx = 0
		case "2":
			m.deps.ruleIdx = 1
		case "3":
			m.deps.ruleIdx = 2
		case "left":
			m.deps.srcIdx = (m.deps.srcIdx + len(m.deps.options) - 1) % len(m.deps.options)
		case "right":
			m.deps.srcIdx = (m.deps.srcIdx + 1) % len(m.deps.options)
		case "up":
			m.deps.tgtIdx = (m.deps.tgtIdx + len(m.deps.options) - 1) % len(m.deps.options)
		case "down":
			m.deps.tgtIdx = (m.deps.tgtIdx + 1) % len(m.deps.options)
		}
		return m, nil
	}

	switch msg.String() {
	case "esc":
		m.mode = viewMain
		return m.triggerDashboardRefresh()
	case "up", "k":
		if m.deps.cursor > 0 {
			m.deps.cursor--
		}
	case "down", "j":
		m.deps.cursor++
		m.deps.clampCursor()
	case "n", "a":
		m.startCreateDep()
	case "d", "delete":
		return m.deleteSelectedDep(), nil
	}
	return m, nil
}

func (m Model) updateDepsMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	if m.deps.sub == depsCreate {
		switch {
		case m.zones.Get("dep-src-prev").InBounds(msg):
			m.deps.srcIdx = (m.deps.srcIdx + len(m.deps.options) - 1) % len(m.deps.options)
		case m.zones.Get("dep-src-next").InBounds(msg):
			m.deps.srcIdx = (m.deps.srcIdx + 1) % len(m.deps.options)
		case m.zones.Get("dep-tgt-prev").InBounds(msg):
			m.deps.tgtIdx = (m.deps.tgtIdx + len(m.deps.options) - 1) % len(m.deps.options)
		case m.zones.Get("dep-tgt-next").InBounds(msg):
			m.deps.tgtIdx = (m.deps.tgtIdx + 1) % len(m.deps.options)
		case m.zones.Get("dep-save").InBounds(msg):
			return m.saveNewDep(), nil
		case m.zones.Get("dep-cancel").InBounds(msg):
			m.deps.sub = depsList
		default:
			for i := range store.AllRuleTypes {
				if m.zones.Get(fmt.Sprintf("dep-rule-%d", i)).InBounds(msg) {
					m.deps.ruleIdx = i
					break
				}
			}
		}
		return m, nil
	}

	switch {
	case m.zones.Get("dep-new").InBounds(msg):
		m.startCreateDep()
	case m.zones.Get("dep-del").InBounds(msg):
		return m.deleteSelectedDep(), nil
	case m.zones.Get("dep-back").InBounds(msg):
		m.mode = viewMain
		return m.triggerDashboardRefresh()
	default:
		for i := range m.deps.rules {
			if m.zones.Get(fmt.Sprintf("dep-row-%d", i)).InBounds(msg) {
				m.deps.cursor = i
				break
			}
		}
	}
	return m, nil
}

func (m Model) viewDeps() string {
	if m.deps.sub == depsCreate {
		return m.viewDepsCreate()
	}
	return m.viewDepsList()
}

func (m Model) viewDepsList() string {
	r := m.theme.R
	w := max(m.width, 54)

	header := m.theme.Title.Render(" "+i18n.T("app.title")+" ") + "  " +
		r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Render(i18n.T("deps.title"))

	toolbar := " " +
		m.zones.Mark("dep-new", m.theme.Button.Render(" + "+i18n.T("deps.btn.new")+" ")) + " " +
		m.zones.Mark("dep-del", m.theme.ButtonErr.Render(" ✕ "+i18n.T("sidebar.del")+" ")) + " " +
		m.zones.Mark("dep-back", m.theme.ButtonOff.Render(" ← "+i18n.T("admin.btn.back")+" "))

	colSrc := (w - 4) * 33 / 100
	colRule := (w - 4) * 34 / 100
	colTgt := (w - 4) - colSrc - colRule

	hdrSt := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.DefaultAccent))
	lines := []string{
		hdrSt.Render(fmt.Sprintf(" %s %s %s",
			ui.PadRight(i18n.T("deps.col.source"), colSrc),
			ui.PadRight(i18n.T("deps.col.rule"), colRule),
			ui.PadRight(i18n.T("deps.col.target"), colTgt),
		)),
		m.theme.Border.Render(strings.Repeat("─", w)),
	}

	if len(m.deps.rules) == 0 {
		lines = append(lines, " "+m.theme.Muted.Render(i18n.T("deps.empty")))
	} else {
		for i, d := range m.deps.rules {
			srcTxt := ui.Sanitize(d.SourceServerLabel + " / " + d.SourceServiceName)
			ruleTxt := i18n.T("deps.rule." + d.RuleType)
			tgtTxt := ui.Sanitize(d.TargetServerLabel + " / " + d.TargetServiceName)

			row := fmt.Sprintf(" %s %s %s",
				ui.PadRight(srcTxt, colSrc),
				ui.PadRight(ruleTxt, colRule),
				ui.PadRight(tgtTxt, colTgt),
			)
			if i == m.deps.cursor {
				row = m.theme.Selected.Render(ui.PadRight(row, w))
			}
			lines = append(lines, m.zones.Mark(fmt.Sprintf("dep-row-%d", i), row))
		}
	}

	vis := max(m.height-6, 4)
	for len(lines) < vis {
		lines = append(lines, "")
	}

	footer := " " + m.theme.GoodStyle.Render(m.deps.statusMsg)
	if m.deps.statusErr {
		footer = " " + m.theme.ErrStyle.Render(m.deps.statusMsg)
	}
	help := " " + m.theme.Help.Render(i18n.T("deps.help"))

	return strings.Join([]string{header, toolbar, strings.Join(lines[:vis], "\n"), footer, help}, "\n")
}

func (m Model) viewDepsCreate() string {
	r := m.theme.R
	cardW := min(68, max(m.width-4, 42))

	srcLabel := ui.Sanitize(m.deps.options[m.deps.srcIdx].Label())
	tgtLabel := ui.Sanitize(m.deps.options[m.deps.tgtIdx].Label())

	srcRow := "  " + m.zones.Mark("dep-src-prev", m.theme.ButtonOff.Render(" ◀ ")) + "  " +
		r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Render(ui.Truncate(srcLabel, cardW-18)) + "  " +
		m.zones.Mark("dep-src-next", m.theme.ButtonOff.Render(" ▶ "))

	tgtRow := "  " + m.zones.Mark("dep-tgt-prev", m.theme.ButtonOff.Render(" ◀ ")) + "  " +
		r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Render(ui.Truncate(tgtLabel, cardW-18)) + "  " +
		m.zones.Mark("dep-tgt-next", m.theme.ButtonOff.Render(" ▶ "))

	var ruleLines []string
	for i, rt := range store.AllRuleTypes {
		box := "( )"
		st := m.theme.Muted
		if i == m.deps.ruleIdx {
			box = "(•)"
			st = m.theme.GoodStyle
		}
		ruleLines = append(ruleLines, m.zones.Mark(fmt.Sprintf("dep-rule-%d", i), st.Render("    "+box+" "+i18n.T("deps.rule."+rt))))
	}

	btns := "  " + m.zones.Mark("dep-save", m.theme.Button.Render(" "+i18n.T("deps.btn.save")+" ")) + "   " +
		m.zones.Mark("dep-cancel", m.theme.ButtonOff.Render(" "+i18n.T("setup.btn.cancel")+" "))

	lblSt := r.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent)).Bold(true)
	parts := []string{
		m.theme.Title.Render(" " + i18n.T("deps.form.title") + " "),
		"",
		lblSt.Render("  " + i18n.T("deps.col.source") + ":"),
		srcRow,
		"",
		lblSt.Render("  " + i18n.T("deps.col.rule") + ":"),
		strings.Join(ruleLines, "\n"),
		"",
		lblSt.Render("  " + i18n.T("deps.col.target") + ":"),
		tgtRow,
		"",
		btns,
	}
	if m.deps.statusMsg != "" {
		parts = append(parts, "", "  "+m.theme.ErrStyle.Render("✕ "+m.deps.statusMsg))
	}

	card := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(ui.DefaultAccent)).
		Width(cardW).
		Padding(1, 2).
		Render(strings.Join(parts, "\n"))

	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, card)
}
