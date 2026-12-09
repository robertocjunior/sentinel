package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/robertocjunior/sentinel/internal/auth"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/ui"
)

func (m Model) View() string {
	var content string
	switch m.mode {
	case viewBootstrap:
		content = m.viewBootstrap()
	case viewLogin:
		content = m.viewLogin()
	case viewSetup:
		content = m.viewSetup()
	case viewPicker:
		content = m.viewPicker()
	case viewAdmin:
		content = m.viewAdmin()
	default:
		content = m.viewMain()
	}
	return m.zones.Scan(content)
}

func (m Model) viewMain() string {
	r := m.theme.R
	W := max(m.width, 40)

	// 1. Clean TopBar (navi style: full-width dark bar, title + scope left, user + logout right)
	scope := i18n.T("sidebar.all")
	if m.selectedSrv >= 0 && m.selectedSrv < len(m.servers) {
		srv := m.servers[m.selectedSrv]
		scope = fmt.Sprintf("%s (%s:%d)", ui.Sanitize(srv.DisplayLabel()), ui.Sanitize(srv.Host), srv.Port)
	}
	spin := ""
	if m.loading {
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏", "⠋", "⠙"}
		spin = " " + m.theme.GoodStyle.Render(frames[m.animFrame%len(frames)])
	}
	leftTop := m.theme.Title.Render(" "+i18n.T("app.title")+" ") + spin + "  " +
		r.NewStyle().Foreground(lipgloss.Color(ui.ColorText)).Background(lipgloss.Color(ui.ColorBarBg)).Render(scope)

	userBadge := ""
	if m.principal != nil {
		role := strings.Join(m.principal.GroupNames, ",")
		if m.principal.IsAdmin {
			role = "admin"
		} else if role == "" {
			role = "-"
		}
		userBadge = r.NewStyle().Foreground(lipgloss.Color(ui.ColorSubText)).Background(lipgloss.Color(ui.ColorBarBg)).Render(
			fmt.Sprintf("%s (%s)  ", ui.Sanitize(m.principal.Username), ui.Sanitize(role)),
		)
	}
	logoutLink := m.zones.Mark("btn-logout", r.NewStyle().Foreground(lipgloss.Color(ui.ColorMuted)).Background(lipgloss.Color(ui.ColorBarBg)).Render("⏻ "+i18n.T("btn.logout")+" "))
	rightTop := userBadge + logoutLink

	gap := max(W-ansi.StringWidth(leftTop)-ansi.StringWidth(rightTop), 1)
	topBar := leftTop + m.theme.TopBar.Render(strings.Repeat(" ", gap)) + rightTop

	// 2. Clean secondary header bar (filter input on left, subtle text links on right — no loud buttons)
	var leftSub string
	if m.filtering {
		leftSub = " " + m.filterInput.View()
	} else if m.filterInput.Value() != "" {
		leftSub = " " + m.theme.WarnStyle.Render("/ "+ui.Sanitize(m.filterInput.Value())) + " " + m.theme.Muted.Render("(Esc)")
	} else {
		leftSub = " " + m.zones.Mark("btn-filter", m.theme.Muted.Render("/ "+i18n.T("btn.filter")+"..."))
	}

	var links []string
	if m.principal.Can(auth.PermConfigServers) {
		links = append(links, m.zones.Mark("srv-add", m.theme.ActionLink.Render("+ "+i18n.T("sidebar.add_short"))))
	}
	if m.principal.Can(auth.PermConfigServices) {
		links = append(links, m.zones.Mark("btn-pick", m.theme.ActionLink.Render("⚙ "+i18n.T("btn.services"))))
	}
	if m.principal.Can(auth.PermConfigDependencies) {
		links = append(links, m.zones.Mark("btn-deps", m.theme.ActionLink.Render("⛓ "+i18n.T("btn.deps"))))
	}
	if m.principal.Can(auth.PermAdminUsers) {
		links = append(links, m.zones.Mark("btn-admin", m.theme.ActionLink.Render("👥 "+i18n.T("btn.users"))))
	}
	links = append(links,
		m.zones.Mark("btn-refresh", m.theme.ActionLink.Render("⟳ F5")),
		m.zones.Mark("btn-help", m.theme.ActionLink.Render("? F1")),
	)
	rightSub := strings.Join(links, m.theme.Border.Render("·")) + " "
	subGap := max(W-ansi.StringWidth(leftSub)-ansi.StringWidth(rightSub), 1)
	subBar := leftSub + strings.Repeat(" ", subGap) + rightSub

	// 3. Split body (Sidebar | Services Table) with explicit focus styling like navi
	showSide := W >= 64
	sideW := 0
	if showSide {
		sideW = min(24, max(18, W/5))
	}
	mainW := W - sideW
	if showSide {
		mainW-- // vertical divider │
	}
	if mainW < 24 {
		mainW = 24
	}

	visRows := m.listVisibleRows()
	mainPane := m.renderDashboardPane(mainW, visRows)

	var body string
	if showSide {
		sidePane := m.renderSidebar(sideW, visRows+2)
		divChar := m.theme.Border.Render("│")
		divLines := make([]string, visRows+2)
		for i := range divLines {
			divLines[i] = divChar
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top, sidePane, strings.Join(divLines, "\n"), mainPane)
	} else {
		body = mainPane
	}

	// 4. Footer (2 lines, navi style: StatusBar + Selected item details)
	runningCnt := 0
	for _, item := range m.filtered {
		if strings.EqualFold(item.Service.Status, "Running") {
			runningCnt++
		}
	}
	rightStat := fmt.Sprintf(" %d %s • %d running ", len(m.filtered), strings.ToLower(i18n.T("btn.services")), runningCnt)
	leftStatTxt := m.statusMsg
	if leftStatTxt == "" {
		leftStatTxt = i18n.T("status.hint_right_click")
	}
	leftStatSt := m.theme.StatusBar
	if m.statusIsErr {
		leftStatSt = r.NewStyle().Foreground(lipgloss.Color(ui.ColorErr)).Background(lipgloss.Color(ui.ColorBarBg)).Bold(true)
	}
	leftStat := leftStatSt.Render(" " + ui.Truncate(leftStatTxt, max(W-ansi.StringWidth(rightStat)-2, 10)))
	rightStatRendered := m.theme.StatusBar.Render(rightStat)
	statGap := max(W-ansi.StringWidth(leftStat)-ansi.StringWidth(rightStatRendered), 0)
	statusBar := leftStat + m.theme.StatusBar.Render(strings.Repeat(" ", statGap)) + rightStatRendered

	detailLine := " " + m.theme.Help.Render(ui.Truncate(m.buildDetailLine(), max(W-2, 10)))

	base := strings.Join([]string{topBar, subBar, body, statusBar, detailLine}, "\n")

	// 5. Floating overlays (preserved background, navi style)
	switch m.modal {
	case modalDeps:
		return ui.OverlayCentered(base, m.renderDepsModalBox(), W, m.height)
	case modalHelp, modalConfirmAction, modalConfirmDelServer:
		return ui.OverlayCentered(base, m.renderModalBox(), W, m.height)
	}
	if m.menu != nil {
		return ui.Overlay(base, m.renderContextMenuBox(), m.menu.x, m.menu.y, W, m.height)
	}
	return base
}

func (m Model) buildDetailLine() string {
	if row, ok := m.currentRow(); ok {
		return fmt.Sprintf("%s / %s  •  %s  •  %s  │  %s",
			ui.Sanitize(row.Server.DisplayLabel()),
			ui.Sanitize(row.Service.Name),
			ui.Sanitize(row.Service.Status),
			ui.Sanitize(row.Service.StartType),
			i18n.T("status.hint_right_click"),
		)
	}
	return i18n.T("help.lines")
}

func (m Model) renderSidebar(w, h int) string {
	r := m.theme.R
	titleSt := m.theme.PaneTitle
	if m.focus == paneSidebar {
		titleSt = m.theme.PaneTitleOn
	}

	lines := make([]string, 0, h)
	lines = append(lines, titleSt.Render(" "+ui.PadRight(i18n.T("sidebar.servers"), w-1)))
	lines = append(lines, m.theme.Border.Render(strings.Repeat("─", w)))

	renderItem := func(zoneID, label string, selected bool) string {
		if selected {
			bar := r.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent)).Background(lipgloss.Color(ui.DefaultSelected)).Render("▌")
			st := m.theme.Selected
			if m.focus != paneSidebar {
				bar = r.NewStyle().Foreground(lipgloss.Color(ui.ColorMuted)).Background(lipgloss.Color("#25303C")).Render("▌")
				st = m.theme.SelectedDim
			}
			return m.zones.Mark(zoneID, bar+st.Render(ui.PadRight(" "+label, w-1)))
		}
		return m.zones.Mark(zoneID, r.NewStyle().Foreground(lipgloss.Color(ui.ColorSubText)).Render(ui.PadRight("  "+label, w)))
	}

	lines = append(lines, renderItem("srv-all", "★ "+i18n.T("sidebar.all"), m.selectedSrv == -1))
	for i, srv := range m.servers {
		lines = append(lines, renderItem(fmt.Sprintf("srv-%d", i), ui.Sanitize(srv.DisplayLabel()), i == m.selectedSrv))
	}

	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", w))
	}
	return strings.Join(lines[:h], "\n")
}

func (m Model) renderDashboardPane(w, visRows int) string {
	r := m.theme.R

	colServer := 16
	colStatus := 13
	colStart := 10
	rem := w - colServer - colStatus - colStart - 6
	if rem < 16 {
		rem = 16
	}
	colName := rem * 42 / 100
	if colName < 10 {
		colName = 10
	}
	colDisp := rem - colName
	if colDisp < 6 {
		colDisp = 6
	}

	hdrStyle := m.theme.PaneTitle
	if m.focus == paneServices {
		hdrStyle = m.theme.PaneTitleOn
	}
	hdr := fmt.Sprintf("  %s %s %s %s %s",
		ui.PadRight(i18n.T("col.server"), colServer),
		ui.PadRight(i18n.T("col.name"), colName),
		ui.PadRight(i18n.T("col.display"), colDisp),
		ui.PadRight(i18n.T("col.status"), colStatus),
		ui.PadRight(i18n.T("col.start"), colStart),
	)

	lines := make([]string, 0, visRows+2)
	lines = append(lines, hdrStyle.Render(ui.PadRight(ui.Truncate(hdr, w), w)))
	lines = append(lines, m.theme.Border.Render(strings.Repeat("─", w)))

	if len(m.filtered) == 0 {
		msg := i18n.T("status.no_monitored")
		if m.loading {
			msg = i18n.T("status.loading_dashboard", "count", len(m.rows))
		}
		lines = append(lines, "  "+m.theme.Muted.Render(ui.Truncate(msg, max(w-3, 4))))
		for len(lines) < visRows+2 {
			lines = append(lines, strings.Repeat(" ", w))
		}
		return strings.Join(lines, "\n")
	}

	for i := 0; i < visRows; i++ {
		idx := m.offset + i
		if idx >= len(m.filtered) {
			lines = append(lines, strings.Repeat(" ", w))
			continue
		}
		item := m.filtered[idx]
		srvCol := ui.PadRight(ui.Sanitize(item.Server.DisplayLabel()), colServer)
		name := ui.PadRight(ui.Sanitize(item.Service.Name), colName)
		disp := ui.PadRight(ui.Sanitize(item.Service.DisplayName), colDisp)
		stRaw := ui.Sanitize(item.Service.Status)
		startType := ui.PadRight(ui.Sanitize(item.Service.StartType), colStart)

		var icon string
		var stStyle lipgloss.Style
		switch strings.ToLower(stRaw) {
		case "running":
			icon = "● "
			stStyle = m.theme.GoodStyle
		case "stopped":
			icon = "○ "
			stStyle = m.theme.ErrStyle
		case "offline", "notfound":
			icon = "✕ "
			stStyle = m.theme.ErrStyle
		default:
			icon = "◐ "
			stStyle = m.theme.WarnStyle
		}
		stText := ui.PadRight(icon+stRaw, colStatus)

		var row string
		if idx == m.cursor {
			line := fmt.Sprintf(" %s %s %s %s %s", srvCol, name, disp, stText, startType)
			if m.focus == paneServices {
				bar := r.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent)).Background(lipgloss.Color(ui.DefaultSelected)).Render("▌")
				row = bar + m.theme.Selected.Render(ui.PadRight(ui.Truncate(line, w-1), w-1))
			} else {
				bar := r.NewStyle().Foreground(lipgloss.Color(ui.ColorMuted)).Background(lipgloss.Color("#25303C")).Render("▌")
				row = bar + m.theme.SelectedDim.Render(ui.PadRight(ui.Truncate(line, w-1), w-1))
			}
		} else {
			row = fmt.Sprintf("  %s %s %s %s %s",
				r.NewStyle().Foreground(lipgloss.Color(ui.ColorSubText)).Render(srvCol),
				r.NewStyle().Foreground(lipgloss.Color(ui.ColorText)).Render(name),
				r.NewStyle().Foreground(lipgloss.Color(ui.ColorMuted)).Render(disp),
				stStyle.Render(stText),
				m.theme.Muted.Render(startType),
			)
		}
		lines = append(lines, m.zones.Mark(fmt.Sprintf("svc-%d", idx), row))
	}

	return strings.Join(lines, "\n")
}

func (m Model) renderModalBox() string {
	r := m.theme.R
	var box string

	switch m.modal {
	case modalHelp:
		body := strings.Join([]string{
			m.theme.Title.Render(" " + i18n.T("help.title") + " "),
			"",
			r.NewStyle().Foreground(lipgloss.Color(ui.ColorText)).Render(i18n.T("help.lines")),
			"",
			m.theme.Muted.Render(i18n.T("help.close")),
		}, "\n")
		box = r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(ui.DefaultAccent)).
			Background(lipgloss.Color("#161B22")).
			Width(min(72, max(m.width-6, 30))).
			Padding(1, 2).
			Render(body)

	case modalConfirmAction:
		msg := i18n.T("confirm.body",
			"action", strings.ToUpper(string(m.pendingAction)),
			"service", ui.Sanitize(m.pendingRow.Service.Name),
			"host", ui.Sanitize(m.pendingRow.Server.Host),
		)
		btns := m.zones.Mark("modal-ok", m.theme.ButtonErr.Render(" "+i18n.T("confirm.btn.ok")+" ")) + "   " +
			m.zones.Mark("modal-cancel", m.theme.ButtonOff.Render(" "+i18n.T("confirm.btn.cancel")+" "))
		body := strings.Join([]string{
			m.theme.Title.Render(" " + i18n.T("confirm.title") + " "),
			"",
			r.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Render(msg),
			"",
			btns,
		}, "\n")
		box = r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(ui.ColorWarn)).
			Background(lipgloss.Color("#161B22")).
			Width(min(58, max(m.width-6, 30))).
			Padding(1, 2).
			Render(body)

	case modalConfirmDelServer:
		name := ""
		if srv, ok := m.activeServerForEdit(); ok {
			name = ui.Sanitize(srv.DisplayLabel())
		}
		msg := i18n.T("confirm.del_server", "name", name)
		btns := m.zones.Mark("modal-ok", m.theme.ButtonErr.Render(" "+i18n.T("confirm.btn.ok")+" ")) + "   " +
			m.zones.Mark("modal-cancel", m.theme.ButtonOff.Render(" "+i18n.T("confirm.btn.cancel")+" "))
		body := strings.Join([]string{
			m.theme.Title.Render(" " + i18n.T("confirm.title") + " "),
			"",
			r.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Render(msg),
			"",
			btns,
		}, "\n")
		box = r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(ui.ColorErr)).
			Background(lipgloss.Color("#161B22")).
			Width(min(54, max(m.width-6, 30))).
			Padding(1, 2).
			Render(body)
	}

	return box
}
