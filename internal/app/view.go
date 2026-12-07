package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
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
	case viewDeps:
		content = m.viewDeps()
	default:
		content = m.viewMain()
	}
	return m.zones.Scan(content)
}

func (m Model) viewMain() string {
	r := m.theme.R

	// 1. Top bar (navi style)
	scopeInfo := " " + i18n.T("sidebar.all")
	if m.selectedSrv >= 0 && m.selectedSrv < len(m.servers) {
		srv := m.servers[m.selectedSrv]
		proto := "http"
		if srv.UseHTTPS {
			proto = "https"
		}
		scopeInfo = fmt.Sprintf(" %s (%s://%s:%d | %s)",
			ui.Sanitize(srv.DisplayLabel()),
			proto,
			ui.Sanitize(srv.Host),
			srv.Port,
			ui.Sanitize(srv.Username),
		)
	}
	spin := ""
	if m.loading {
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏", "⠋", "⠙"}
		spin = " " + m.theme.GoodStyle.Render(frames[m.animFrame%len(frames)])
	}
	userTag := ""
	if m.principal != nil {
		role := strings.Join(m.principal.GroupNames, ",")
		if m.principal.IsAdmin {
			role = "ADMIN"
		} else if role == "" {
			role = "-"
		}
		userTag = fmt.Sprintf("  [%s • %s]", ui.Sanitize(m.principal.Username), ui.Sanitize(role))
	}
	header := m.theme.Title.Render(" "+i18n.T("app.title")+" ") + spin +
		r.NewStyle().Foreground(lipgloss.Color("#CCCCCC")).Render(ui.Truncate(scopeInfo+userTag, max(m.width-16, 10)))

	// 2. Action toolbar (clickable via bubblezone, permission-aware)
	btnSt := func(perm string, on lipgloss.Style) lipgloss.Style {
		if m.principal.Can(perm) {
			return on
		}
		return m.theme.ButtonOff
	}
	toolbar := " " +
		m.zones.Mark("btn-start", btnSt(auth.PermServiceStart, m.theme.Button).Render(" ▶ "+i18n.T("btn.start")+" ")) + " " +
		m.zones.Mark("btn-stop", btnSt(auth.PermServiceStop, m.theme.ButtonErr).Render(" ■ "+i18n.T("btn.stop")+" ")) + " " +
		m.zones.Mark("btn-restart", btnSt(auth.PermServiceRestart, m.theme.ButtonPri).Render(" ↻ "+i18n.T("btn.restart")+" ")) + " " +
		m.zones.Mark("btn-pick", btnSt(auth.PermConfigServices, m.theme.ButtonPri).Render(" ⚙ "+i18n.T("btn.services")+" ")) + " " +
		m.zones.Mark("btn-deps", btnSt(auth.PermConfigDependencies, m.theme.ButtonPri).Render(" ⛓ "+i18n.T("btn.deps")+" ")) + " " +
		m.zones.Mark("btn-refresh", m.theme.ButtonOff.Render(" ⟳ "+i18n.T("btn.refresh")+" ")) + " " +
		m.zones.Mark("btn-filter", m.theme.ButtonOff.Render(" / "+i18n.T("btn.filter")+" "))
	if m.principal.Can(auth.PermAdminUsers) {
		toolbar += " " + m.zones.Mark("btn-admin", m.theme.ButtonPri.Render(" 👥 "+i18n.T("btn.users")+" "))
	}
	toolbar += " " + m.zones.Mark("btn-help", m.theme.ButtonOff.Render(" ? "+i18n.T("btn.help")+" ")) +
		" " + m.zones.Mark("btn-logout", m.theme.ButtonOff.Render(" ⏻ "+i18n.T("btn.logout")+" "))

	// 3. Body: optional sidebar (hidden when width < 64, like navi hideSide) + unified dashboard table
	showSide := m.width >= 64
	sideW := 0
	if showSide {
		sideW = min(24, max(18, m.width/4))
	}
	mainW := m.width - sideW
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
		dividerLines := make([]string, visRows+2)
		divChar := m.theme.Border.Render("│")
		for i := range dividerLines {
			dividerLines[i] = divChar
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top, sidePane, strings.Join(dividerLines, "\n"), mainPane)
	} else {
		body = mainPane
	}

	// 4. Footer / filter / status
	var footer string
	if m.filtering {
		footer = " " + m.filterInput.View()
	} else if m.filterInput.Value() != "" {
		footer = " " + m.theme.WarnStyle.Render(i18n.T("status.filter_active", "query", ui.Sanitize(m.filterInput.Value()), "count", len(m.filtered)))
	} else if m.statusIsErr {
		footer = " " + m.theme.ErrStyle.Render(ui.Truncate(m.statusMsg, max(m.width-2, 10)))
	} else {
		footer = " " + m.theme.GoodStyle.Render(ui.Truncate(m.statusMsg, max(m.width-2, 10)))
	}

	helpBar := " " + m.theme.Help.Render(ui.Truncate(i18n.T("help.lines"), max(m.width-2, 10)))

	screen := strings.Join([]string{header, toolbar, body, footer, helpBar}, "\n")

	if m.modal != modalNone {
		return m.renderModalOverlay()
	}
	return screen
}

func (m Model) renderSidebar(w, h int) string {
	r := m.theme.R
	lines := make([]string, 0, h)
	lines = append(lines, r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.DefaultAccent)).Render(" "+ui.PadRight(i18n.T("sidebar.servers"), w-1)))
	lines = append(lines, m.theme.Border.Render(strings.Repeat("─", w)))

	// "All Servers" unified item
	allRow := ui.PadRight(" ★ "+i18n.T("sidebar.all"), w)
	if m.selectedSrv == -1 {
		allRow = m.theme.Selected.Render(allRow)
	} else {
		allRow = r.NewStyle().Foreground(lipgloss.Color("#CCCCCC")).Render(allRow)
	}
	lines = append(lines, m.zones.Mark("srv-all", allRow))

	for i, srv := range m.servers {
		label := " " + ui.Sanitize(srv.DisplayLabel())
		row := ui.PadRight(label, w)
		if i == m.selectedSrv {
			row = m.theme.Selected.Render(row)
		} else {
			row = r.NewStyle().Foreground(lipgloss.Color("#CCCCCC")).Render(row)
		}
		lines = append(lines, m.zones.Mark(fmt.Sprintf("srv-%d", i), row))
	}

	// Fill remaining height before action buttons
	for len(lines) < h-3 {
		lines = append(lines, strings.Repeat(" ", w))
	}

	if m.principal.Can(auth.PermConfigServers) {
		addBtn := m.zones.Mark("srv-add", m.theme.ButtonPri.Render(ui.Truncate(i18n.T("sidebar.add"), max(w-2, 4))))
		editBtn := m.zones.Mark("srv-edit", m.theme.ButtonOff.Render(i18n.T("sidebar.edit")))
		delBtn := m.zones.Mark("srv-del", m.theme.ButtonOff.Render(i18n.T("sidebar.del")))
		lines = append(lines, " "+addBtn)
		lines = append(lines, " "+editBtn+" "+delBtn)
	}
	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", w))
	}
	return strings.Join(lines[:h], "\n")
}

func (m Model) renderDashboardPane(w, visRows int) string {
	r := m.theme.R

	colServer := 16
	colStatus := 12
	colStart := 10
	rem := w - colServer - colStatus - colStart - 5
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

	hdrStyle := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.DefaultAccent))
	hdr := fmt.Sprintf(" %s %s %s %s %s",
		ui.PadRight(i18n.T("col.server"), colServer),
		ui.PadRight(i18n.T("col.name"), colName),
		ui.PadRight(i18n.T("col.display"), colDisp),
		ui.PadRight(i18n.T("col.status"), colStatus),
		ui.PadRight(i18n.T("col.start"), colStart),
	)

	lines := make([]string, 0, visRows+2)
	lines = append(lines, hdrStyle.Render(ui.Truncate(hdr, w)))
	lines = append(lines, m.theme.Border.Render(strings.Repeat("─", w)))

	if len(m.filtered) == 0 {
		msg := i18n.T("status.no_monitored")
		if m.loading {
			msg = i18n.T("status.loading_dashboard", "count", len(m.rows))
		}
		lines = append(lines, " "+m.theme.Muted.Render(ui.Truncate(msg, max(w-2, 4))))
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
		stPad := ui.PadRight(stRaw, colStatus)
		startType := ui.PadRight(ui.Sanitize(item.Service.StartType), colStart)

		var row string
		if idx == m.cursor {
			line := fmt.Sprintf(" %s %s %s %s %s", srvCol, name, disp, stPad, startType)
			row = m.theme.Selected.Render(ui.PadRight(line, w))
		} else {
			var stStyled string
			switch strings.ToLower(stRaw) {
			case "running":
				stStyled = m.theme.GoodStyle.Render(stPad)
			case "stopped", "offline", "notfound":
				stStyled = m.theme.ErrStyle.Render(stPad)
			default:
				stStyled = m.theme.WarnStyle.Render(stPad)
			}
			row = fmt.Sprintf(" %s %s %s %s %s",
				r.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent)).Render(srvCol),
				r.NewStyle().Foreground(lipgloss.Color("#EEEEEE")).Render(name),
				r.NewStyle().Foreground(lipgloss.Color("#BBBBBB")).Render(disp),
				stStyled,
				m.theme.Muted.Render(startType),
			)
		}
		lines = append(lines, m.zones.Mark(fmt.Sprintf("svc-%d", idx), row))
	}

	return strings.Join(lines, "\n")
}

func (m Model) renderModalOverlay() string {
	r := m.theme.R
	var box string

	switch m.modal {
	case modalHelp:
		body := strings.Join([]string{
			m.theme.Title.Render(" " + i18n.T("help.title") + " "),
			"",
			r.NewStyle().Foreground(lipgloss.Color("#EEEEEE")).Render(i18n.T("help.lines")),
			"",
			m.theme.Muted.Render(i18n.T("help.close")),
		}, "\n")
		box = r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(ui.DefaultAccent)).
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
			Width(min(54, max(m.width-6, 30))).
			Padding(1, 2).
			Render(body)
	}

	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}
