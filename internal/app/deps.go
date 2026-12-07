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
	options     []depOption // all OTHER monitored services (can be cross-server)
	optByID     map[int64]depOption
	scroll      int
	statusMsg   string
	statusErr   bool
}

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

	m.mode = viewDeps
	m.deps = d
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
	// Pick a default target not already used in this block when possible.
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

func (d *depsState) cycleTarget(blockIdx, condIdx, delta int) {
	if len(d.options) == 0 || blockIdx < 0 || blockIdx >= len(d.blocks) {
		return
	}
	next := d.cloneBlocks()
	if condIdx < 0 || condIdx >= len(next[blockIdx].Conditions) {
		return
	}
	curID := next[blockIdx].Conditions[condIdx].TargetMonitoredID
	idx := 0
	for i, opt := range d.options {
		if opt.MonitoredID == curID {
			idx = i
			break
		}
	}
	idx = (idx + delta + len(d.options)) % len(d.options)
	next[blockIdx].Conditions[condIdx].TargetMonitoredID = d.options[idx].MonitoredID
	d.blocks = next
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
	switch msg.String() {
	case "esc":
		m.mode = viewMain
		return m.triggerDashboardRefresh()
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
	case m.zones.Get("dep-back").InBounds(msg):
		m.mode = viewMain
		return m.triggerDashboardRefresh()
	}

	// Block & condition interactions
	for bi, blk := range m.deps.blocks {
		if m.zones.Get(fmt.Sprintf("dep-add-and-%d", bi)).InBounds(msg) {
			m.deps.addAndCondition(bi)
			return m, nil
		}
		for ci := range blk.Conditions {
			switch {
			case m.zones.Get(fmt.Sprintf("dep-tprev-%d-%d", bi, ci)).InBounds(msg):
				m.deps.cycleTarget(bi, ci, -1)
				return m, nil
			case m.zones.Get(fmt.Sprintf("dep-tnext-%d-%d", bi, ci)).InBounds(msg):
				m.deps.cycleTarget(bi, ci, 1)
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

func (m Model) viewDeps() string {
	r := m.theme.R
	d := m.deps
	w := max(m.width, 60)

	// 1. Header focused on the selected service
	header := m.theme.Title.Render(" "+i18n.T("app.title")+" ") + "  " +
		r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Render(
			ui.Truncate(i18n.T("deps.title_for", "service", ui.Sanitize(d.sourceLabel)), max(w-16, 12)),
		)

	// 2. Trigger tabs + action buttons
	var trigTabs []string
	for i, act := range triggerActions {
		st := m.theme.ButtonOff
		if i == d.triggerIdx {
			st = m.theme.ButtonPri
		}
		trigTabs = append(trigTabs, m.zones.Mark(fmt.Sprintf("dep-trig-%d", i), st.Render(" "+i18n.T("deps.trig."+string(act))+" ")))
	}
	toolbar := " " + strings.Join(trigTabs, " ") + "  │  " +
		m.zones.Mark("dep-add-or", m.theme.Button.Render(" + "+i18n.T("deps.btn.add_or")+" ")) + " " +
		m.zones.Mark("dep-save", m.theme.ButtonPri.Render(" ✓ "+i18n.T("deps.btn.save")+" ")) + " " +
		m.zones.Mark("dep-clear", m.theme.ButtonOff.Render(" "+i18n.T("picker.btn.clear")+" ")) + " " +
		m.zones.Mark("dep-back", m.theme.ButtonOff.Render(" ← "+i18n.T("admin.btn.back")+" "))

	// 3. Visual programming blocks (SE / E / OU)
	kwIf := r.NewStyle().Bold(true).Background(lipgloss.Color(ui.DefaultAccent)).Foreground(lipgloss.Color(ui.ColorWhite)).Padding(0, 1)
	kwAnd := r.NewStyle().Bold(true).Background(lipgloss.Color(ui.ColorGood)).Foreground(lipgloss.Color("#000000")).Padding(0, 1)
	kwOr := r.NewStyle().Bold(true).Background(lipgloss.Color(ui.ColorWarn)).Foreground(lipgloss.Color("#000000")).Padding(0, 2)
	condRunSt := r.NewStyle().Bold(true).Background(lipgloss.Color("#0E6E4A")).Foreground(lipgloss.Color(ui.ColorWhite)).Padding(0, 1)
	condStopSt := r.NewStyle().Bold(true).Background(lipgloss.Color("#9E2F2F")).Foreground(lipgloss.Color(ui.ColorWhite)).Padding(0, 1)
	condNotRunSt := r.NewStyle().Bold(true).Background(lipgloss.Color("#8A6D1D")).Foreground(lipgloss.Color(ui.ColorWhite)).Padding(0, 1)
	targetSt := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Background(lipgloss.Color("#263545")).Padding(0, 1)

	cardW := min(w-4, 96)
	var bodyChunks []string

	if len(d.blocks) == 0 {
		emptyCard := r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(ui.ColorBorder)).
			Width(cardW).
			Padding(1, 2).
			Render(m.theme.Muted.Render(i18n.T("deps.empty_blocks")))
		bodyChunks = append(bodyChunks, " "+emptyCard)
	} else {
		for bi, blk := range d.blocks {
			if bi > 0 {
				orLine := strings.Repeat(" ", max(cardW/2-4, 2)) + kwOr.Render(i18n.T("deps.kw.or"))
				bodyChunks = append(bodyChunks, orLine)
			}

			var blkLines []string
			blkTitle := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.DefaultAccent)).Render(
				fmt.Sprintf("%s %d", i18n.T("deps.block_label"), bi+1),
			)
			blkLines = append(blkLines, blkTitle)

			for ci, cond := range blk.Conditions {
				kw := kwAnd.Render(" " + i18n.T("deps.kw.and") + " ")
				if ci == 0 {
					kw = kwIf.Render(" " + i18n.T("deps.kw.if") + " ")
				}

				tLabel := fmt.Sprintf("#%d", cond.TargetMonitoredID)
				if opt, ok := d.optByID[cond.TargetMonitoredID]; ok {
					tLabel = ui.Sanitize(opt.Label())
				}
				tPrev := m.zones.Mark(fmt.Sprintf("dep-tprev-%d-%d", bi, ci), m.theme.ButtonOff.Render("◀"))
				tNext := m.zones.Mark(fmt.Sprintf("dep-tnext-%d-%d", bi, ci), m.theme.ButtonOff.Render("▶"))
				tBox := targetSt.Render(ui.PadRight(ui.Truncate(tLabel, max(cardW-48, 16)), max(cardW-48, 16)))

				var cSt lipgloss.Style
				switch cond.Condition {
				case store.CondRunning:
					cSt = condRunSt
				case store.CondStopped:
					cSt = condStopSt
				default:
					cSt = condNotRunSt
				}
				cBtn := m.zones.Mark(fmt.Sprintf("dep-cond-%d-%d", bi, ci), cSt.Render(i18n.T("deps.cond."+cond.Condition)))
				rmBtn := m.zones.Mark(fmt.Sprintf("dep-rm-%d-%d", bi, ci), m.theme.ButtonErr.Render("✕"))

				blkLines = append(blkLines, fmt.Sprintf("%s  %s%s%s  %s  %s", kw, tPrev, tBox, tNext, cBtn, rmBtn))
			}

			addAndBtn := m.zones.Mark(fmt.Sprintf("dep-add-and-%d", bi), m.theme.ButtonOff.Render(" + "+i18n.T("deps.btn.add_and")+" "))
			blkLines = append(blkLines, "      "+addAndBtn)

			box := r.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color(ui.DefaultAccent)).
				Width(cardW).
				Padding(0, 1).
				Render(strings.Join(blkLines, "\n"))

			for _, ln := range strings.Split(box, "\n") {
				bodyChunks = append(bodyChunks, " "+ln)
			}
		}
	}

	// Scrollable body area
	allBodyLines := strings.Split(strings.Join(bodyChunks, "\n"), "\n")
	visH := max(m.height-7, 6)
	maxScroll := max(len(allBodyLines)-visH, 0)
	scroll := min(d.scroll, maxScroll)
	end := min(scroll+visH, len(allBodyLines))
	visibleBody := append([]string(nil), allBodyLines[scroll:end]...)
	for len(visibleBody) < visH {
		visibleBody = append(visibleBody, "")
	}

	// 4. Human-readable boolean expression preview
	preview := m.buildExpressionPreview()
	previewBar := " " + m.theme.WarnStyle.Render(ui.Truncate(preview, max(w-2, 10)))

	// 5. Status & Help
	statusBar := " " + m.theme.GoodStyle.Render(d.statusMsg)
	if d.statusErr {
		statusBar = " " + m.theme.ErrStyle.Render(d.statusMsg)
	}
	helpBar := " " + m.theme.Help.Render(ui.Truncate(i18n.T("deps.help"), max(w-2, 10)))

	return strings.Join([]string{
		header,
		toolbar,
		strings.Join(visibleBody, "\n"),
		previewBar,
		statusBar,
		helpBar,
	}, "\n")
}

func (m Model) buildExpressionPreview() string {
	d := m.deps
	if len(d.blocks) == 0 {
		return i18n.T("deps.preview.none", "action", i18n.T("deps.trig."+d.currentTrigger()))
	}
	var orParts []string
	for _, blk := range d.blocks {
		var andParts []string
		for _, c := range blk.Conditions {
			lbl := fmt.Sprintf("#%d", c.TargetMonitoredID)
			if opt, ok := d.optByID[c.TargetMonitoredID]; ok {
				lbl = opt.Label()
			}
			andParts = append(andParts, fmt.Sprintf("%s %s", ui.Sanitize(lbl), i18n.T("deps.cond."+c.Condition)))
		}
		if len(andParts) > 0 {
			orParts = append(orParts, "("+strings.Join(andParts, " "+i18n.T("deps.kw.and")+" ")+")")
		}
	}
	return fmt.Sprintf("%s %s -> %s",
		i18n.T("deps.kw.if"),
		strings.Join(orParts, " "+i18n.T("deps.kw.or")+" "),
		i18n.T("deps.trig."+d.currentTrigger()),
	)
}
