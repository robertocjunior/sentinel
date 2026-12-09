package app

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/robertocjunior/sentinel/internal/auth"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/ui"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

type depOption struct {
	MonitoredID int64
	ServerLabel string
	ServiceName string
}

func (o depOption) Label() string {
	return fmt.Sprintf("%s / %s", o.ServerLabel, o.ServiceName)
}

var triggerActions = []winrm.Action{
	winrm.ActionStart,
	winrm.ActionStop,
	winrm.ActionRestart,
}

type depsState struct {
	sourceMonID int64
	sourceLabel string
	triggerIdx  int // 0=start, 1=stop, 2=restart
	blocks      []store.RuleBlock
	options     []depOption // all OTHER monitored services
	optByID     map[int64]depOption
	scroll      int
	statusMsg   string
	statusErr   bool

	// Inline target selector popup inside the modal
	selectingTarget bool
	selBlockIdx     int
	selCondIdx      int
}

// openDeps opens the block-rules editor as a floating overlay modal over the
// currently selected service on the main screen.
func (m Model) openDeps() Model {
	if !m.principal.Can(auth.PermConfigDependencies) {
		m.statusMsg = i18n.T("auth.err.denied")
		m.statusIsErr = true
		return m
	}
	row, ok := m.currentRow()
	if !ok {
		m.statusMsg = i18n.T("deps.err.select_first")
		m.statusIsErr = true
		return m
	}
	monID, err := m.store.FindMonitoredID(row.Server.ID, row.Service.Name)
	if err != nil {
		m.statusMsg = i18n.T("deps.err.select_first")
		m.statusIsErr = true
		return m
	}

	d := depsState{
		sourceMonID: monID,
		sourceLabel: fmt.Sprintf("%s / %s", row.Server.DisplayLabel(), row.Service.Name),
		triggerIdx:  0,
	}
	d.loadOptions(m.store)
	d.loadBlocks(m.store)

	m.deps = d
	m.modal = modalDeps
	return m
}

func (d *depsState) currentTrigger() string {
	return string(triggerActions[d.triggerIdx])
}

func (d *depsState) loadOptions(st *store.Store) {
	srvs, _ := st.ListServers()
	srvLabel := map[int64]string{}
	for _, s := range srvs {
		srvLabel[s.ID] = s.DisplayLabel()
	}
	mons, _ := st.ListAllMonitored()
	opts := make([]depOption, 0, len(mons))
	byID := map[int64]depOption{}
	for _, ms := range mons {
		opt := depOption{
			MonitoredID: ms.ID,
			ServerLabel: srvLabel[ms.ServerID],
			ServiceName: ms.ServiceName,
		}
		byID[ms.ID] = opt
		if ms.ID != d.sourceMonID {
			opts = append(opts, opt)
		}
	}
	d.options = opts
	d.optByID = byID
}

func (d *depsState) loadBlocks(st *store.Store) {
	blks, err := st.GetRuleBlocks(d.sourceMonID, d.currentTrigger())
	if err != nil {
		d.statusMsg = ui.Sanitize(err.Error())
		d.statusErr = true
		d.blocks = nil
		return
	}
	d.blocks = blks
	d.scroll = 0
	d.selectingTarget = false
}

func (d *depsState) cloneBlocks() []store.RuleBlock {
	out := make([]store.RuleBlock, len(d.blocks))
	for i, b := range d.blocks {
		conds := make([]store.RuleCondition, len(b.Conditions))
		copy(conds, b.Conditions)
		out[i] = store.RuleBlock{Conditions: conds}
	}
	return out
}

func (d *depsState) addOrBlock() {
	if len(d.options) == 0 {
		d.statusMsg = i18n.T("deps.err.need_two")
		d.statusErr = true
		return
	}
	next := d.cloneBlocks()
	next = append(next, store.RuleBlock{
		Conditions: []store.RuleCondition{
			{TargetMonitoredID: d.options[0].MonitoredID, Condition: store.CondRunning},
		},
	})
	d.blocks = next
	d.statusMsg = ""
	d.statusErr = false
}

func (d *depsState) addAndCondition(blockIdx int) {
	if len(d.options) == 0 || blockIdx < 0 || blockIdx >= len(d.blocks) {
		return
	}
	next := d.cloneBlocks()
	used := map[int64]bool{}
	for _, c := range next[blockIdx].Conditions {
		used[c.TargetMonitoredID] = true
	}
	chosen := d.options[0].MonitoredID
	for _, opt := range d.options {
		if !used[opt.MonitoredID] {
			chosen = opt.MonitoredID
			break
		}
	}
	next[blockIdx].Conditions = append(next[blockIdx].Conditions, store.RuleCondition{
		TargetMonitoredID: chosen,
		Condition:         store.CondRunning,
	})
	d.blocks = next
	d.statusMsg = ""
	d.statusErr = false
}

func (d *depsState) setTarget(blockIdx, condIdx int, targetMonID int64) {
	if blockIdx < 0 || blockIdx >= len(d.blocks) {
		return
	}
	next := d.cloneBlocks()
	if condIdx < 0 || condIdx >= len(next[blockIdx].Conditions) {
		return
	}
	next[blockIdx].Conditions[condIdx].TargetMonitoredID = targetMonID
	d.blocks = next
	d.selectingTarget = false
}

func (d *depsState) cycleCondition(blockIdx, condIdx int) {
	if blockIdx < 0 || blockIdx >= len(d.blocks) {
		return
	}
	next := d.cloneBlocks()
	if condIdx < 0 || condIdx >= len(next[blockIdx].Conditions) {
		return
	}
	cur := next[blockIdx].Conditions[condIdx].Condition
	next[blockIdx].Conditions[condIdx].Condition = store.NextCondition(cur)
	d.blocks = next
}

func (d *depsState) removeCondition(blockIdx, condIdx int) {
	if blockIdx < 0 || blockIdx >= len(d.blocks) {
		return
	}
	next := d.cloneBlocks()
	if condIdx < 0 || condIdx >= len(next[blockIdx].Conditions) {
		return
	}
	conds := next[blockIdx].Conditions
	next[blockIdx].Conditions = append(conds[:condIdx], conds[condIdx+1:]...)
	if len(next[blockIdx].Conditions) == 0 {
		next = append(next[:blockIdx], next[blockIdx+1:]...)
	}
	d.blocks = next
}

func (m Model) saveDepBlocks() Model {
	if err := m.store.SaveRuleBlocks(m.deps.sourceMonID, m.deps.currentTrigger(), m.deps.blocks); err != nil {
		m.deps.statusMsg = ui.Sanitize(err.Error())
		m.deps.statusErr = true
		return m
	}
	m.deps.statusMsg = i18n.T("deps.saved")
	m.deps.statusErr = false
	return m
}

func (m Model) updateDepsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.deps.selectingTarget {
		if msg.String() == "esc" {
			m.deps.selectingTarget = false
		}
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		return m, nil
	case "ctrl+s":
		return m.saveDepBlocks(), nil
	case "n", "+":
		m.deps.addOrBlock()
	case "tab":
		m.deps.triggerIdx = (m.deps.triggerIdx + 1) % len(triggerActions)
		m.deps.loadBlocks(m.store)
		m.deps.statusMsg = ""
		m.deps.statusErr = false
	case "up", "k":
		if m.deps.scroll > 0 {
			m.deps.scroll--
		}
	case "down", "j":
		m.deps.scroll++
	}
	return m, nil
}

func (m Model) updateDepsMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button == tea.MouseButtonWheelUp {
		if m.deps.scroll > 0 {
			m.deps.scroll--
		}
		return m, nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		m.deps.scroll++
		return m, nil
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	// If inline target picker list is open, pick clicked option or close.
	if m.deps.selectingTarget {
		for i, opt := range m.deps.options {
			if m.zones.Get(fmt.Sprintf("dep-opt-%d", i)).InBounds(msg) {
				m.deps.setTarget(m.deps.selBlockIdx, m.deps.selCondIdx, opt.MonitoredID)
				return m, nil
			}
		}
		m.deps.selectingTarget = false
		return m, nil
	}

	// Trigger tabs
	for i := range triggerActions {
		if m.zones.Get(fmt.Sprintf("dep-trig-%d", i)).InBounds(msg) {
			if m.deps.triggerIdx != i {
				m.deps.triggerIdx = i
				m.deps.loadBlocks(m.store)
				m.deps.statusMsg = ""
				m.deps.statusErr = false
			}
			return m, nil
		}
	}

	switch {
	case m.zones.Get("dep-add-or").InBounds(msg):
		m.deps.addOrBlock()
		return m, nil
	case m.zones.Get("dep-save").InBounds(msg):
		return m.saveDepBlocks(), nil
	case m.zones.Get("dep-clear").InBounds(msg):
		m.deps.blocks = nil
		m.deps.statusMsg = ""
		m.deps.statusErr = false
		return m, nil
	case m.zones.Get("dep-close").InBounds(msg):
		m.modal = modalNone
		return m, nil
	}

	for bi, blk := range m.deps.blocks {
		if m.zones.Get(fmt.Sprintf("dep-add-and-%d", bi)).InBounds(msg) {
			m.deps.addAndCondition(bi)
			return m, nil
		}
		for ci := range blk.Conditions {
			switch {
			case m.zones.Get(fmt.Sprintf("dep-target-%d-%d", bi, ci)).InBounds(msg):
				m.deps.selectingTarget = true
				m.deps.selBlockIdx = bi
				m.deps.selCondIdx = ci
				return m, nil
			case m.zones.Get(fmt.Sprintf("dep-cond-%d-%d", bi, ci)).InBounds(msg):
				m.deps.cycleCondition(bi, ci)
				return m, nil
			case m.zones.Get(fmt.Sprintf("dep-rm-%d-%d", bi, ci)).InBounds(msg):
				m.deps.removeCondition(bi, ci)
				return m, nil
			}
		}
	}
	return m, nil
}

// renderDepsModalBox renders the clean minimalist block-rules modal for overlay.
func (m Model) renderDepsModalBox() string {
	r := m.theme.R
	d := m.deps
	boxW := min(max(m.width-10, 56), 80)
	innerW := boxW - 4

	titleSt := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite))
	accentSt := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.DefaultAccent))
	andSt := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorGood))
	orSt := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWarn))
	sepLine := m.theme.Border.Render(strings.Repeat("─", innerW))

	// Title
	title := accentSt.Render("⛓ ") + titleSt.Render(ui.Truncate(i18n.T("deps.title_for", "service", ui.Sanitize(d.sourceLabel)), innerW-3))

	// Clean trigger tabs (no noisy backgrounds)
	var tabs []string
	for i, act := range triggerActions {
		lbl := i18n.T("deps.trig." + string(act))
		if i == d.triggerIdx {
			tabs = append(tabs, m.zones.Mark(fmt.Sprintf("dep-trig-%d", i), m.theme.Selected.Render(" "+lbl+" ")))
		} else {
			tabs = append(tabs, m.zones.Mark(fmt.Sprintf("dep-trig-%d", i), m.theme.Muted.Render(" "+lbl+" ")))
		}
	}
	tabRow := strings.Join(tabs, "  ")

	// Body: either inline target-service selector OR clean SE/E/OU blocks
	var bodyLines []string
	if d.selectingTarget {
		bodyLines = append(bodyLines, accentSt.Render(i18n.T("deps.pick_target")))
		bodyLines = append(bodyLines, "")
		for i, opt := range d.options {
			row := r.NewStyle().Foreground(lipgloss.Color(ui.ColorText)).Render("  ▸ " + ui.Truncate(ui.Sanitize(opt.Label()), innerW-6))
			bodyLines = append(bodyLines, m.zones.Mark(fmt.Sprintf("dep-opt-%d", i), ui.PadRight(row, innerW)))
		}
	} else if len(d.blocks) == 0 {
		bodyLines = append(bodyLines, "")
		bodyLines = append(bodyLines, m.theme.Muted.Render(ui.Truncate(i18n.T("deps.empty_blocks"), innerW)))
		bodyLines = append(bodyLines, "")
		addBtn := m.zones.Mark("dep-add-or", accentSt.Render("+ "+i18n.T("deps.btn.add_or")))
		bodyLines = append(bodyLines, addBtn)
	} else {
		tgtW := max(innerW-36, 18)
		for bi, blk := range d.blocks {
			if bi > 0 {
				orDivider := m.theme.Border.Render("── ") + orSt.Render(i18n.T("deps.kw.or")) + m.theme.Border.Render(" "+strings.Repeat("─", max(innerW-8, 4)))
				bodyLines = append(bodyLines, "", orDivider, "")
			}
			bodyLines = append(bodyLines, m.theme.Muted.Render(fmt.Sprintf("%s %d:", i18n.T("deps.block_label"), bi+1)))

			for ci, cond := range blk.Conditions {
				kw := andSt.Render(fmt.Sprintf(" %2s ", i18n.T("deps.kw.and")))
				if ci == 0 {
					kw = accentSt.Render(fmt.Sprintf(" %2s ", i18n.T("deps.kw.if")))
				}

				tLabel := fmt.Sprintf("#%d", cond.TargetMonitoredID)
				if opt, ok := d.optByID[cond.TargetMonitoredID]; ok {
					tLabel = ui.Sanitize(opt.Label())
				}
				tStyled := r.NewStyle().
					Foreground(lipgloss.Color(ui.ColorWhite)).
					Background(lipgloss.Color("#222B35")).
					Render(" " + ui.PadRight(ui.Truncate(tLabel, tgtW), tgtW) + " ▾ ")
				tBtn := m.zones.Mark(fmt.Sprintf("dep-target-%d-%d", bi, ci), tStyled)

				var cColor string
				switch cond.Condition {
				case store.CondRunning:
					cColor = ui.ColorGood
				case store.CondStopped:
					cColor = ui.ColorErr
				default:
					cColor = ui.ColorWarn
				}
				cTxt := i18n.T("deps.cond." + cond.Condition)
				cBtn := m.zones.Mark(
					fmt.Sprintf("dep-cond-%d-%d", bi, ci),
					r.NewStyle().Foreground(lipgloss.Color(cColor)).Bold(true).Render("["+cTxt+"]"),
				)
				rmBtn := m.zones.Mark(fmt.Sprintf("dep-rm-%d-%d", bi, ci), m.theme.Muted.Render(" ✕"))

				bodyLines = append(bodyLines, fmt.Sprintf("%s %s  %s%s", kw, tBtn, cBtn, rmBtn))
			}

			addAnd := m.zones.Mark(fmt.Sprintf("dep-add-and-%d", bi), m.theme.Muted.Render("     + "+i18n.T("deps.btn.add_and")))
			bodyLines = append(bodyLines, addAnd)
		}

		bodyLines = append(bodyLines, "")
		addOr := m.zones.Mark("dep-add-or", accentSt.Render("+ "+i18n.T("deps.btn.add_or")))
		bodyLines = append(bodyLines, addOr)
	}

	// Scroll window inside modal
	maxBodyH := max(m.height-13, 6)
	if len(bodyLines) > maxBodyH {
		maxScr := len(bodyLines) - maxBodyH
		scr := min(d.scroll, maxScr)
		bodyLines = bodyLines[scr : scr+maxBodyH]
	}

	// Footer buttons
	actions := m.zones.Mark("dep-save", m.theme.Button.Render(" "+i18n.T("deps.btn.save")+" ")) + "  " +
		m.zones.Mark("dep-clear", m.theme.ButtonOff.Render(" "+i18n.T("picker.btn.clear")+" ")) + "  " +
		m.zones.Mark("dep-close", m.theme.ButtonOff.Render(" "+i18n.T("deps.btn.close")+" "))

	parts := []string{
		title,
		tabRow,
		sepLine,
		strings.Join(bodyLines, "\n"),
		sepLine,
		actions,
	}
	if d.statusMsg != "" {
		st := m.theme.GoodStyle
		if d.statusErr {
			st = m.theme.ErrStyle
		}
		parts = append(parts, st.Render(ui.Truncate(d.statusMsg, innerW)))
	}

	return r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(ui.DefaultAccent)).
		Background(lipgloss.Color("#161B22")).
		Width(boxW).
		Padding(1, 2).
		Render(strings.Join(parts, "\n"))
}
