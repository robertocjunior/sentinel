package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/robertocjunior/sentinel/internal/auth"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/ui"
)

type adminTab int

const (
	adminTabUsers adminTab = iota
	adminTabGroups
)

type adminSubMode int

const (
	adminList adminSubMode = iota
	adminEditUser
	adminEditGroup
)

type adminState struct {
	tab       adminTab
	sub       adminSubMode
	users     []store.UserRecord
	groups    []store.GroupRecord
	cursor    int
	statusMsg string
	statusErr bool

	// User form
	editUserID int64
	uName      textinput.Model
	uPass      textinput.Model
	uIsAdmin   bool
	uActive    bool
	uGroups    map[int64]bool
	uFocus     int // 0=name, 1=pass

	// Group form
	editGroupID int64
	gName       textinput.Model
	gDesc       textinput.Model
	gPerms      map[string]bool
	gFocus      int // 0=name, 1=desc
}

func (m Model) openAdmin() Model {
	if !m.principal.Can(auth.PermAdminUsers) {
		m.statusMsg = i18n.T("auth.err.denied")
		m.statusIsErr = true
		return m
	}
	m.mode = viewAdmin
	m.admin = adminState{
		tab: adminTabUsers,
		sub: adminList,
	}
	m.admin.reload(m.store)
	return m
}

func (a *adminState) reload(st *store.Store) {
	a.users, _ = st.ListUsers()
	a.groups, _ = st.ListGroups()
	a.clampCursor()
}

func (a *adminState) clampCursor() {
	n := len(a.users)
	if a.tab == adminTabGroups {
		n = len(a.groups)
	}
	if n == 0 {
		a.cursor = 0
		return
	}
	if a.cursor >= n {
		a.cursor = n - 1
	}
	if a.cursor < 0 {
		a.cursor = 0
	}
}

func (m *Model) startEditUser(existing *store.UserRecord) {
	mk := func(ph string, pw bool) textinput.Model {
		ti := textinput.New()
		ti.Placeholder = ph
		ti.CharLimit = 64
		ti.Width = 34
		ti.Prompt = ""
		ti.TextStyle = m.theme.R.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Bold(true)
		ti.PlaceholderStyle = m.theme.R.NewStyle().Foreground(lipgloss.Color("#555555"))
		ti.Cursor.Style = m.theme.R.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent))
		if pw {
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '•'
		}
		return ti
	}

	m.admin.sub = adminEditUser
	m.admin.statusMsg = ""
	m.admin.statusErr = false
	m.admin.uGroups = map[int64]bool{}
	m.admin.uFocus = 0

	passPH := i18n.T("auth.placeholder.pass_min")
	if existing != nil {
		passPH = i18n.T("setup.placeholder.pass_edit")
	}
	m.admin.uName = mk(i18n.T("auth.placeholder.user"), false)
	m.admin.uPass = mk(passPH, true)

	if existing != nil {
		m.admin.editUserID = existing.ID
		m.admin.uName.SetValue(existing.Username)
		m.admin.uIsAdmin = existing.IsAdmin
		m.admin.uActive = existing.Active
		for _, gid := range existing.GroupIDs {
			m.admin.uGroups[gid] = true
		}
	} else {
		m.admin.editUserID = 0
		m.admin.uIsAdmin = false
		m.admin.uActive = true
	}
	m.admin.uName.Focus()
	m.admin.uPass.Blur()
}

func (m *Model) startEditGroup(existing *store.GroupRecord) {
	mk := func(ph string, limit int) textinput.Model {
		ti := textinput.New()
		ti.Placeholder = ph
		ti.CharLimit = limit
		ti.Width = 38
		ti.Prompt = ""
		ti.TextStyle = m.theme.R.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Bold(true)
		ti.PlaceholderStyle = m.theme.R.NewStyle().Foreground(lipgloss.Color("#555555"))
		ti.Cursor.Style = m.theme.R.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent))
		return ti
	}

	m.admin.sub = adminEditGroup
	m.admin.statusMsg = ""
	m.admin.statusErr = false
	m.admin.gPerms = map[string]bool{}
	m.admin.gFocus = 0
	m.admin.gName = mk(i18n.T("admin.group.ph_name"), 48)
	m.admin.gDesc = mk(i18n.T("admin.group.ph_desc"), 96)

	if existing != nil {
		m.admin.editGroupID = existing.ID
		m.admin.gName.SetValue(existing.Name)
		m.admin.gDesc.SetValue(existing.Description)
		for _, p := range existing.Permissions {
			m.admin.gPerms[p] = true
		}
	} else {
		m.admin.editGroupID = 0
		m.admin.gPerms[auth.PermServiceView] = true
	}
	m.admin.gName.Focus()
	m.admin.gDesc.Blur()
}

func (m Model) saveAdminUser() Model {
	name := strings.TrimSpace(m.admin.uName.Value())
	pass := m.admin.uPass.Value()
	var gids []int64
	for gid, ok := range m.admin.uGroups {
		if ok {
			gids = append(gids, gid)
		}
	}

	var err error
	if m.admin.editUserID == 0 {
		_, err = m.store.CreateUser(name, pass, m.admin.uIsAdmin, gids)
	} else {
		err = m.store.UpdateUser(m.admin.editUserID, name, pass, m.admin.uIsAdmin, m.admin.uActive, gids)
	}
	if err != nil {
		m.admin.statusMsg = ui.Sanitize(err.Error())
		m.admin.statusErr = true
		return m
	}

	// Refresh current principal if editing self.
	if m.principal != nil && m.admin.editUserID == m.principal.UserID {
		if p, err := m.store.LoadPrincipal(m.principal.UserID); err == nil {
			m.principal = p
		}
	}

	m.admin.sub = adminList
	m.admin.reload(m.store)
	m.admin.statusMsg = i18n.T("admin.saved")
	m.admin.statusErr = false
	return m
}

func (m Model) saveAdminGroup() Model {
	name := strings.TrimSpace(m.admin.gName.Value())
	desc := strings.TrimSpace(m.admin.gDesc.Value())
	var perms []string
	for _, p := range auth.AllPermissions {
		if m.admin.gPerms[p] {
			perms = append(perms, p)
		}
	}
	if _, err := m.store.SaveGroup(m.admin.editGroupID, name, desc, perms); err != nil {
		m.admin.statusMsg = ui.Sanitize(err.Error())
		m.admin.statusErr = true
		return m
	}
	if m.principal != nil {
		if p, err := m.store.LoadPrincipal(m.principal.UserID); err == nil {
			m.principal = p
		}
	}
	m.admin.sub = adminList
	m.admin.reload(m.store)
	m.admin.statusMsg = i18n.T("admin.saved")
	m.admin.statusErr = false
	return m
}

func (m Model) updateAdminKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.admin.sub {
	case adminEditUser:
		switch msg.String() {
		case "esc":
			m.admin.sub = adminList
			return m, nil
		case "tab":
			m.admin.uFocus = (m.admin.uFocus + 1) % 2
			if m.admin.uFocus == 0 {
				m.admin.uName.Focus()
				m.admin.uPass.Blur()
			} else {
				m.admin.uName.Blur()
				m.admin.uPass.Focus()
			}
			return m, nil
		case "ctrl+s":
			return m.saveAdminUser(), nil
		}
		var cmd tea.Cmd
		if m.admin.uFocus == 0 {
			m.admin.uName, cmd = m.admin.uName.Update(msg)
		} else {
			m.admin.uPass, cmd = m.admin.uPass.Update(msg)
		}
		return m, cmd

	case adminEditGroup:
		switch msg.String() {
		case "esc":
			m.admin.sub = adminList
			return m, nil
		case "tab":
			m.admin.gFocus = (m.admin.gFocus + 1) % 2
			if m.admin.gFocus == 0 {
				m.admin.gName.Focus()
				m.admin.gDesc.Blur()
			} else {
				m.admin.gName.Blur()
				m.admin.gDesc.Focus()
			}
			return m, nil
		case "ctrl+s":
			return m.saveAdminGroup(), nil
		}
		var cmd tea.Cmd
		if m.admin.gFocus == 0 {
			m.admin.gName, cmd = m.admin.gName.Update(msg)
		} else {
			m.admin.gDesc, cmd = m.admin.gDesc.Update(msg)
		}
		return m, cmd
	}

	// List mode
	switch msg.String() {
	case "esc":
		m.mode = viewMain
		return m.triggerDashboardRefresh()
	case "tab":
		if m.admin.tab == adminTabUsers {
			m.admin.tab = adminTabGroups
		} else {
			m.admin.tab = adminTabUsers
		}
		m.admin.cursor = 0
		m.admin.clampCursor()
	case "up", "k":
		if m.admin.cursor > 0 {
			m.admin.cursor--
		}
	case "down", "j":
		m.admin.cursor++
		m.admin.clampCursor()
	case "n", "a":
		if m.admin.tab == adminTabUsers {
			m.startEditUser(nil)
		} else {
			m.startEditGroup(nil)
		}
	case "e", "enter":
		if m.admin.tab == adminTabUsers && m.admin.cursor < len(m.admin.users) {
			u := m.admin.users[m.admin.cursor]
			m.startEditUser(&u)
		} else if m.admin.tab == adminTabGroups && m.admin.cursor < len(m.admin.groups) {
			g := m.admin.groups[m.admin.cursor]
			m.startEditGroup(&g)
		}
	case "d", "delete":
		return m.deleteSelectedAdminItem(), nil
	}
	return m, nil
}

func (m Model) deleteSelectedAdminItem() Model {
	if m.admin.tab == adminTabUsers && m.admin.cursor < len(m.admin.users) {
		u := m.admin.users[m.admin.cursor]
		if err := m.store.DeleteUser(u.ID); err != nil {
			m.admin.statusMsg = ui.Sanitize(err.Error())
			m.admin.statusErr = true
			return m
		}
		m.admin.reload(m.store)
		m.admin.statusMsg = i18n.T("admin.deleted")
		m.admin.statusErr = false
	} else if m.admin.tab == adminTabGroups && m.admin.cursor < len(m.admin.groups) {
		g := m.admin.groups[m.admin.cursor]
		if err := m.store.DeleteGroup(g.ID); err != nil {
			m.admin.statusMsg = ui.Sanitize(err.Error())
			m.admin.statusErr = true
			return m
		}
		m.admin.reload(m.store)
		m.admin.statusMsg = i18n.T("admin.deleted")
		m.admin.statusErr = false
	}
	return m
}

func (m Model) updateAdminMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	switch m.admin.sub {
	case adminEditUser:
		switch {
		case m.zones.Get("adm-u-name").InBounds(msg):
			m.admin.uFocus = 0
			m.admin.uName.Focus()
			m.admin.uPass.Blur()
		case m.zones.Get("adm-u-pass").InBounds(msg):
			m.admin.uFocus = 1
			m.admin.uName.Blur()
			m.admin.uPass.Focus()
		case m.zones.Get("adm-u-admin").InBounds(msg):
			m.admin.uIsAdmin = !m.admin.uIsAdmin
		case m.zones.Get("adm-u-active").InBounds(msg):
			m.admin.uActive = !m.admin.uActive
		case m.zones.Get("adm-u-save").InBounds(msg):
			return m.saveAdminUser(), nil
		case m.zones.Get("adm-u-cancel").InBounds(msg):
			m.admin.sub = adminList
		default:
			for _, g := range m.admin.groups {
				if m.zones.Get(fmt.Sprintf("adm-ug-%d", g.ID)).InBounds(msg) {
					next := map[int64]bool{}
					for k, v := range m.admin.uGroups {
						next[k] = v
					}
					next[g.ID] = !next[g.ID]
					m.admin.uGroups = next
					break
				}
			}
		}
		return m, nil

	case adminEditGroup:
		switch {
		case m.zones.Get("adm-g-name").InBounds(msg):
			m.admin.gFocus = 0
			m.admin.gName.Focus()
			m.admin.gDesc.Blur()
		case m.zones.Get("adm-g-desc").InBounds(msg):
			m.admin.gFocus = 1
			m.admin.gName.Blur()
			m.admin.gDesc.Focus()
		case m.zones.Get("adm-g-save").InBounds(msg):
			return m.saveAdminGroup(), nil
		case m.zones.Get("adm-g-cancel").InBounds(msg):
			m.admin.sub = adminList
		default:
			for _, perm := range auth.AllPermissions {
				if m.zones.Get("adm-gp-" + perm).InBounds(msg) {
					next := map[string]bool{}
					for k, v := range m.admin.gPerms {
						next[k] = v
					}
					next[perm] = !next[perm]
					m.admin.gPerms = next
					break
				}
			}
		}
		return m, nil
	}

	// List mode clicks
	switch {
	case m.zones.Get("adm-tab-users").InBounds(msg):
		m.admin.tab = adminTabUsers
		m.admin.cursor = 0
		m.admin.clampCursor()
	case m.zones.Get("adm-tab-groups").InBounds(msg):
		m.admin.tab = adminTabGroups
		m.admin.cursor = 0
		m.admin.clampCursor()
	case m.zones.Get("adm-new").InBounds(msg):
		if m.admin.tab == adminTabUsers {
			m.startEditUser(nil)
		} else {
			m.startEditGroup(nil)
		}
	case m.zones.Get("adm-edit").InBounds(msg):
		if m.admin.tab == adminTabUsers && m.admin.cursor < len(m.admin.users) {
			u := m.admin.users[m.admin.cursor]
			m.startEditUser(&u)
		} else if m.admin.tab == adminTabGroups && m.admin.cursor < len(m.admin.groups) {
			g := m.admin.groups[m.admin.cursor]
			m.startEditGroup(&g)
		}
	case m.zones.Get("adm-del").InBounds(msg):
		return m.deleteSelectedAdminItem(), nil
	case m.zones.Get("adm-back").InBounds(msg):
		m.mode = viewMain
		return m.triggerDashboardRefresh()
	default:
		n := len(m.admin.users)
		if m.admin.tab == adminTabGroups {
			n = len(m.admin.groups)
		}
		for i := 0; i < n; i++ {
			if m.zones.Get(fmt.Sprintf("adm-row-%d", i)).InBounds(msg) {
				m.admin.cursor = i
				break
			}
		}
	}
	return m, nil
}

func (m Model) viewAdmin() string {
	switch m.admin.sub {
	case adminEditUser:
		return m.viewAdminEditUser()
	case adminEditGroup:
		return m.viewAdminEditGroup()
	default:
		return m.viewAdminList()
	}
}

func (m Model) viewAdminList() string {
	r := m.theme.R
	w := max(m.width, 50)

	header := m.theme.Title.Render(" "+i18n.T("app.title")+" ") + "  " +
		r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Render(i18n.T("admin.title"))

	uTabSt, gTabSt := m.theme.ButtonOff, m.theme.ButtonOff
	if m.admin.tab == adminTabUsers {
		uTabSt = m.theme.ButtonPri
	} else {
		gTabSt = m.theme.ButtonPri
	}

	toolbar := " " +
		m.zones.Mark("adm-tab-users", uTabSt.Render(" "+i18n.T("admin.tab.users")+" ")) + " " +
		m.zones.Mark("adm-tab-groups", gTabSt.Render(" "+i18n.T("admin.tab.groups")+" ")) + "  │  " +
		m.zones.Mark("adm-new", m.theme.Button.Render(" + "+i18n.T("admin.btn.new")+" ")) + " " +
		m.zones.Mark("adm-edit", m.theme.ButtonOff.Render(" ✎ "+i18n.T("sidebar.edit")+" ")) + " " +
		m.zones.Mark("adm-del", m.theme.ButtonErr.Render(" ✕ "+i18n.T("sidebar.del")+" ")) + " " +
		m.zones.Mark("adm-back", m.theme.ButtonOff.Render(" ← "+i18n.T("admin.btn.back")+" "))

	hdrSt := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.DefaultAccent))
	var lines []string

	if m.admin.tab == adminTabUsers {
		lines = append(lines, hdrSt.Render(fmt.Sprintf(" %s %s %s %s",
			ui.PadRight(i18n.T("auth.field.user"), 22),
			ui.PadRight(i18n.T("admin.col.role"), 12),
			ui.PadRight(i18n.T("col.status"), 10),
			ui.PadRight(i18n.T("admin.tab.groups"), max(w-48, 12)),
		)))
		lines = append(lines, m.theme.Border.Render(strings.Repeat("─", w)))
		for i, u := range m.admin.users {
			role := i18n.T("admin.role.standard")
			if u.IsAdmin {
				role = "ADMIN"
			}
			st := i18n.T("admin.status.active")
			if !u.Active {
				st = i18n.T("admin.status.inactive")
			}
			grps := strings.Join(u.GroupNames, ", ")
			if grps == "" {
				grps = "-"
			}
			rowTxt := fmt.Sprintf(" %s %s %s %s",
				ui.PadRight(ui.Sanitize(u.Username), 22),
				ui.PadRight(role, 12),
				ui.PadRight(st, 10),
				ui.PadRight(ui.Sanitize(grps), max(w-48, 12)),
			)
			if i == m.admin.cursor {
				rowTxt = m.theme.Selected.Render(ui.PadRight(rowTxt, w))
			}
			lines = append(lines, m.zones.Mark(fmt.Sprintf("adm-row-%d", i), rowTxt))
		}
	} else {
		lines = append(lines, hdrSt.Render(fmt.Sprintf(" %s %s %s",
			ui.PadRight(i18n.T("admin.col.group"), 20),
			ui.PadRight(i18n.T("col.display"), 28),
			ui.PadRight(i18n.T("admin.col.perms"), max(w-52, 12)),
		)))
		lines = append(lines, m.theme.Border.Render(strings.Repeat("─", w)))
		for i, g := range m.admin.groups {
			perms := strings.Join(g.Permissions, ", ")
			if perms == "" {
				perms = "-"
			}
			rowTxt := fmt.Sprintf(" %s %s %s",
				ui.PadRight(ui.Sanitize(g.Name), 20),
				ui.PadRight(ui.Sanitize(g.Description), 28),
				ui.PadRight(ui.Sanitize(perms), max(w-52, 12)),
			)
			if i == m.admin.cursor {
				rowTxt = m.theme.Selected.Render(ui.PadRight(rowTxt, w))
			}
			lines = append(lines, m.zones.Mark(fmt.Sprintf("adm-row-%d", i), rowTxt))
		}
	}

	vis := max(m.height-6, 4)
	for len(lines) < vis {
		lines = append(lines, "")
	}

	footer := " " + m.theme.GoodStyle.Render(m.admin.statusMsg)
	if m.admin.statusErr {
		footer = " " + m.theme.ErrStyle.Render(m.admin.statusMsg)
	}
	help := " " + m.theme.Help.Render(i18n.T("admin.help"))

	return strings.Join([]string{header, toolbar, strings.Join(lines[:vis], "\n"), footer, help}, "\n")
}

func (m Model) viewAdminEditUser() string {
	r := m.theme.R
	cardW := min(58, max(m.width-4, 36))

	renderBox := func(zoneID, label string, focused bool, content string) string {
		lc, bc, pfx := lipgloss.Color("#777777"), lipgloss.Color("#444444"), "  "
		if focused {
			lc, bc, pfx = lipgloss.Color(ui.DefaultAccent), lipgloss.Color(ui.DefaultAccent), "▸ "
		}
		lbl := r.NewStyle().Foreground(lc).Render(pfx + label)
		box := r.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(bc).Width(cardW-6).Padding(0, 1).Render(content)
		return m.zones.Mark(zoneID, lbl+"\n"+box)
	}

	chk := func(on bool) string {
		if on {
			return "[x]"
		}
		return "[ ]"
	}

	adminChk := m.zones.Mark("adm-u-admin", r.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Render("  "+chk(m.admin.uIsAdmin)+" "+i18n.T("admin.user.is_admin")))
	activeChk := m.zones.Mark("adm-u-active", r.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Render("  "+chk(m.admin.uActive)+" "+i18n.T("admin.user.is_active")))

	var grpLines []string
	grpLines = append(grpLines, r.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent)).Bold(true).Render("  "+i18n.T("admin.tab.groups")+":"))
	for _, g := range m.admin.groups {
		st := m.theme.Muted
		if m.admin.uGroups[g.ID] {
			st = m.theme.GoodStyle
		}
		grpLines = append(grpLines, m.zones.Mark(fmt.Sprintf("adm-ug-%d", g.ID), st.Render("    "+chk(m.admin.uGroups[g.ID])+" "+ui.Sanitize(g.Name))))
	}

	btns := "  " + m.zones.Mark("adm-u-save", m.theme.Button.Render(" "+i18n.T("admin.btn.save")+" ")) + "   " +
		m.zones.Mark("adm-u-cancel", m.theme.ButtonOff.Render(" "+i18n.T("setup.btn.cancel")+" "))

	parts := []string{
		m.theme.Title.Render(" " + i18n.T("admin.user.form_title") + " "),
		"",
		renderBox("adm-u-name", i18n.T("auth.field.user"), m.admin.uFocus == 0, m.admin.uName.View()),
		renderBox("adm-u-pass", i18n.T("auth.field.pass"), m.admin.uFocus == 1, m.admin.uPass.View()),
		adminChk + "   " + activeChk,
		"",
		strings.Join(grpLines, "\n"),
		"",
		btns,
	}
	if m.admin.statusMsg != "" {
		parts = append(parts, "", "  "+m.theme.ErrStyle.Render("✕ "+m.admin.statusMsg))
	}

	card := r.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(ui.DefaultAccent)).Width(cardW).Padding(1, 2).Render(strings.Join(parts, "\n"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, card)
}

func (m Model) viewAdminEditGroup() string {
	r := m.theme.R
	cardW := min(64, max(m.width-4, 38))

	renderBox := func(zoneID, label string, focused bool, content string) string {
		lc, bc, pfx := lipgloss.Color("#777777"), lipgloss.Color("#444444"), "  "
		if focused {
			lc, bc, pfx = lipgloss.Color(ui.DefaultAccent), lipgloss.Color(ui.DefaultAccent), "▸ "
		}
		lbl := r.NewStyle().Foreground(lc).Render(pfx + label)
		box := r.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(bc).Width(cardW-6).Padding(0, 1).Render(content)
		return m.zones.Mark(zoneID, lbl+"\n"+box)
	}

	var permLines []string
	permLines = append(permLines, r.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent)).Bold(true).Render("  "+i18n.T("admin.col.perms")+":"))
	for _, perm := range auth.AllPermissions {
		box := "[ ]"
		st := m.theme.Muted
		if m.admin.gPerms[perm] {
			box = "[x]"
			st = m.theme.GoodStyle
		}
		label := i18n.T("perm." + perm)
		permLines = append(permLines, m.zones.Mark("adm-gp-"+perm, st.Render("    "+box+" "+perm+" — "+label)))
	}

	btns := "  " + m.zones.Mark("adm-g-save", m.theme.Button.Render(" "+i18n.T("admin.btn.save")+" ")) + "   " +
		m.zones.Mark("adm-g-cancel", m.theme.ButtonOff.Render(" "+i18n.T("setup.btn.cancel")+" "))

	parts := []string{
		m.theme.Title.Render(" " + i18n.T("admin.group.form_title") + " "),
		"",
		renderBox("adm-g-name", i18n.T("admin.col.group"), m.admin.gFocus == 0, m.admin.gName.View()),
		renderBox("adm-g-desc", i18n.T("col.display"), m.admin.gFocus == 1, m.admin.gDesc.View()),
		"",
		strings.Join(permLines, "\n"),
		"",
		btns,
	}
	if m.admin.statusMsg != "" {
		parts = append(parts, "", "  "+m.theme.ErrStyle.Render("✕ "+m.admin.statusMsg))
	}

	card := r.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(ui.DefaultAccent)).Width(cardW).Padding(1, 2).Render(strings.Join(parts, "\n"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, card)
}
