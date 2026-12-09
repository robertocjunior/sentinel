package app

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/robertocjunior/sentinel/internal/auth"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/ui"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

type menuItem struct {
	id       string
	label    string
	shortcut string
	enabled  bool
	sep      bool
	danger   bool
}

type contextMenu struct {
	x      int
	y      int
	cursor int
	items  []menuItem
}

func (m Model) openServiceContextMenu(x, y int) Model {
	if _, ok := m.currentRow(); !ok {
		return m
	}
	items := []menuItem{
		{id: "start", label: "▶ " + i18n.T("btn.start"), shortcut: "s", enabled: m.principal.Can(auth.PermServiceStart)},
		{id: "stop", label: "■ " + i18n.T("btn.stop"), shortcut: "x", enabled: m.principal.Can(auth.PermServiceStop), danger: true},
		{id: "restart", label: "↻ " + i18n.T("btn.restart"), shortcut: "r", enabled: m.principal.Can(auth.PermServiceRestart)},
		{sep: true},
		{id: "deps", label: "⛓ " + i18n.T("btn.deps"), shortcut: "g", enabled: m.principal.Can(auth.PermConfigDependencies)},
		{id: "pick", label: "⚙ " + i18n.T("btn.services"), shortcut: "m", enabled: m.principal.Can(auth.PermConfigServices)},
		{sep: true},
		{id: "refresh", label: "⟳ " + i18n.T("btn.refresh"), shortcut: "F5", enabled: true},
	}
	m.menu = &contextMenu{x: x, y: y, cursor: firstEnabledMenu(items), items: items}
	return m
}

func (m Model) openServerContextMenu(x, y int) Model {
	if _, ok := m.activeServerForEdit(); !ok {
		return m
	}
	items := []menuItem{
		{id: "pick", label: "⚙ " + i18n.T("btn.services"), shortcut: "m", enabled: m.principal.Can(auth.PermConfigServices)},
		{id: "srv-edit", label: "✎ " + i18n.T("sidebar.edit"), shortcut: "e", enabled: m.principal.Can(auth.PermConfigServers)},
		{sep: true},
		{id: "srv-del", label: "✕ " + i18n.T("sidebar.del"), shortcut: "", enabled: m.principal.Can(auth.PermConfigServers), danger: true},
	}
	m.menu = &contextMenu{x: x, y: y, cursor: firstEnabledMenu(items), items: items}
	return m
}

func firstEnabledMenu(items []menuItem) int {
	for i, it := range items {
		if !it.sep && it.enabled {
			return i
		}
	}
	return 0
}

func (m Model) updateMenuKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.menu == nil {
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.menu = nil
		return m, nil
	case "up", "k":
		next := *m.menu
		for i := 0; i < len(next.items); i++ {
			next.cursor = (next.cursor + len(next.items) - 1) % len(next.items)
			if !next.items[next.cursor].sep && next.items[next.cursor].enabled {
				break
			}
		}
		m.menu = &next
		return m, nil
	case "down", "j":
		next := *m.menu
		for i := 0; i < len(next.items); i++ {
			next.cursor = (next.cursor + 1) % len(next.items)
			if !next.items[next.cursor].sep && next.items[next.cursor].enabled {
				break
			}
		}
		m.menu = &next
		return m, nil
	case "enter":
		if m.menu.cursor >= 0 && m.menu.cursor < len(m.menu.items) {
			it := m.menu.items[m.menu.cursor]
			if !it.sep && it.enabled {
				return m.execMenuAction(it.id)
			}
		}
		m.menu = nil
		return m, nil
	}
	return m, nil
}

func (m Model) updateMenuMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.menu == nil {
		return m, nil
	}
	if msg.Action == tea.MouseActionMotion {
		for i, it := range m.menu.items {
			if !it.sep && it.enabled && m.zones.Get(fmt.Sprintf("ctx-%d", i)).InBounds(msg) {
				next := *m.menu
				next.cursor = i
				m.menu = &next
				break
			}
		}
		return m, nil
	}
	if msg.Action != tea.MouseActionPress {
		return m, nil
	}
	if msg.Button == tea.MouseButtonLeft {
		for i, it := range m.menu.items {
			if !it.sep && m.zones.Get(fmt.Sprintf("ctx-%d", i)).InBounds(msg) {
				if it.enabled {
					return m.execMenuAction(it.id)
				}
				return m, nil
			}
		}
	}
	// Click outside closes menu.
	m.menu = nil
	return m, nil
}

func (m Model) execMenuAction(id string) (Model, tea.Cmd) {
	m.menu = nil
	switch id {
	case "start":
		return m.requestServiceAction(winrm.ActionStart)
	case "stop":
		return m.requestServiceAction(winrm.ActionStop)
	case "restart":
		return m.requestServiceAction(winrm.ActionRestart)
	case "deps":
		return m.openDeps(), nil
	case "pick":
		if !m.principal.Can(auth.PermConfigServices) {
			m.statusMsg = i18n.T("auth.err.denied")
			m.statusIsErr = true
			return m, nil
		}
		if srv, ok := m.activeServerForEdit(); ok {
			return m.openPicker(srv)
		}
	case "refresh":
		return m.triggerDashboardRefresh()
	case "srv-edit":
		if srv, ok := m.activeServerForEdit(); ok {
			m.mode = viewSetup
			m.setup = newSetupForm(m.theme, &srv)
			m.hasCancelForm = true
		}
	case "srv-del":
		if _, ok := m.activeServerForEdit(); ok {
			m.modal = modalConfirmDelServer
		}
	}
	return m, nil
}

func (m Model) renderContextMenuBox() string {
	if m.menu == nil {
		return ""
	}
	r := m.theme.R
	const innerW = 28
	lines := make([]string, 0, len(m.menu.items))

	for i, it := range m.menu.items {
		if it.sep {
			lines = append(lines, m.theme.Border.Render(strings.Repeat("─", innerW)))
			continue
		}
		scW := len(it.shortcut)
		lblW := innerW - scW - 2
		if lblW < 8 {
			lblW = 8
		}
		text := " " + ui.PadRight(it.label, lblW) + it.shortcut + " "
		var styled string
		switch {
		case !it.enabled:
			styled = m.theme.Muted.Render(ui.PadRight(text, innerW))
		case i == m.menu.cursor:
			styled = m.theme.Selected.Render(ui.PadRight(text, innerW))
		case it.danger:
			styled = r.NewStyle().Foreground(lipgloss.Color(ui.ColorErr)).Render(ui.PadRight(text, innerW))
		default:
			styled = r.NewStyle().Foreground(lipgloss.Color(ui.ColorText)).Render(ui.PadRight(text, innerW))
		}
		lines = append(lines, m.zones.Mark(fmt.Sprintf("ctx-%d", i), styled))
	}

	return r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(ui.DefaultAccent)).
		Background(lipgloss.Color("#161B22")).
		Render(strings.Join(lines, "\n"))
}
