package app

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/ui"
)

const (
	fieldName = iota
	fieldHost
	fieldPort
	fieldUser
	fieldPass
	fieldHTTPS
	fieldSave
	fieldCancel
)

type setupForm struct {
	editID   int64
	name     textinput.Model
	host     textinput.Model
	port     textinput.Model
	user     textinput.Model
	pass     textinput.Model
	useHTTPS bool
	focus    int
	errMsg   string
}

func newSetupForm(theme ui.Theme, existing *store.Server) setupForm {
	mk := func(placeholder string, limit int, password bool) textinput.Model {
		ti := textinput.New()
		ti.Placeholder = placeholder
		ti.CharLimit = limit
		ti.Width = 38
		ti.Prompt = ""
		ti.TextStyle = theme.R.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Bold(true)
		ti.PlaceholderStyle = theme.R.NewStyle().Foreground(lipgloss.Color("#555555"))
		ti.Cursor.Style = theme.R.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent))
		if password {
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '•'
		}
		return ti
	}

	passPH := i18n.T("setup.placeholder.pass")
	if existing != nil {
		passPH = i18n.T("setup.placeholder.pass_edit")
	}

	f := setupForm{
		name:  mk(i18n.T("setup.placeholder.name"), 64, false),
		host:  mk(i18n.T("setup.placeholder.host"), 128, false),
		port:  mk(i18n.T("setup.placeholder.port"), 5, false),
		user:  mk(i18n.T("setup.placeholder.user"), 128, false),
		pass:  mk(passPH, 128, true),
		focus: fieldHost,
	}
	f.port.SetValue("5985")

	if existing != nil {
		f.editID = existing.ID
		f.name.SetValue(existing.Name)
		f.host.SetValue(existing.Host)
		f.port.SetValue(strconv.Itoa(existing.Port))
		f.user.SetValue(existing.Username)
		f.useHTTPS = existing.UseHTTPS
	}
	f.syncFocus()
	return f
}

func (f *setupForm) syncFocus() {
	f.name.Blur()
	f.host.Blur()
	f.port.Blur()
	f.user.Blur()
	f.pass.Blur()
	switch f.focus {
	case fieldName:
		f.name.Focus()
	case fieldHost:
		f.host.Focus()
	case fieldPort:
		f.port.Focus()
	case fieldUser:
		f.user.Focus()
	case fieldPass:
		f.pass.Focus()
	}
}

func (f setupForm) updateInputs(msg tea.Msg) (setupForm, tea.Cmd) {
	var cmd tea.Cmd
	switch f.focus {
	case fieldName:
		f.name, cmd = f.name.Update(msg)
	case fieldHost:
		f.host, cmd = f.host.Update(msg)
	case fieldPort:
		f.port, cmd = f.port.Update(msg)
	case fieldUser:
		f.user, cmd = f.user.Update(msg)
	case fieldPass:
		f.pass, cmd = f.pass.Update(msg)
	}
	return f, cmd
}

func (m Model) updateSetupKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	maxField := fieldSave
	if m.hasCancelForm {
		maxField = fieldCancel
	}

	switch msg.String() {
	case "tab", "down":
		m.setup.focus++
		if m.setup.focus > maxField {
			m.setup.focus = fieldName
		}
		m.setup.syncFocus()
		return m, nil
	case "shift+tab", "up":
		m.setup.focus--
		if m.setup.focus < fieldName {
			m.setup.focus = maxField
		}
		m.setup.syncFocus()
		return m, nil
	case "esc":
		if m.hasCancelForm {
			m.mode = viewMain
		}
		return m, nil
	case " ":
		if m.setup.focus == fieldHTTPS {
			m.setup.toggleHTTPS()
			return m, nil
		}
	case "enter":
		switch m.setup.focus {
		case fieldHTTPS:
			m.setup.toggleHTTPS()
			return m, nil
		case fieldCancel:
			if m.hasCancelForm {
				m.mode = viewMain
			}
			return m, nil
		case fieldSave:
			return m.submitSetup()
		default:
			if m.setup.focus == fieldPass {
				return m.submitSetup()
			}
			m.setup.focus++
			m.setup.syncFocus()
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.setup, cmd = m.setup.updateInputs(msg)
	return m, cmd
}

func (f *setupForm) toggleHTTPS() {
	f.useHTTPS = !f.useHTTPS
	curPort := strings.TrimSpace(f.port.Value())
	if f.useHTTPS && (curPort == "" || curPort == "5985") {
		f.port.SetValue("5986")
	} else if !f.useHTTPS && (curPort == "" || curPort == "5986") {
		f.port.SetValue("5985")
	}
}

func (m Model) updateSetupMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	switch {
	case m.zones.Get("setup-name").InBounds(msg):
		m.setup.focus = fieldName
		m.setup.syncFocus()
	case m.zones.Get("setup-host").InBounds(msg):
		m.setup.focus = fieldHost
		m.setup.syncFocus()
	case m.zones.Get("setup-port").InBounds(msg):
		m.setup.focus = fieldPort
		m.setup.syncFocus()
	case m.zones.Get("setup-user").InBounds(msg):
		m.setup.focus = fieldUser
		m.setup.syncFocus()
	case m.zones.Get("setup-pass").InBounds(msg):
		m.setup.focus = fieldPass
		m.setup.syncFocus()
	case m.zones.Get("setup-https").InBounds(msg):
		m.setup.focus = fieldHTTPS
		m.setup.toggleHTTPS()
		m.setup.syncFocus()
	case m.zones.Get("setup-save").InBounds(msg):
		return m.submitSetup()
	case m.hasCancelForm && m.zones.Get("setup-cancel").InBounds(msg):
		m.mode = viewMain
	}
	return m, nil
}

func (m Model) submitSetup() (Model, tea.Cmd) {
	host := strings.TrimSpace(m.setup.host.Value())
	if host == "" {
		m.setup.errMsg = i18n.T("setup.err.host")
		m.setup.focus = fieldHost
		m.setup.syncFocus()
		return m, nil
	}
	port, err := strconv.Atoi(strings.TrimSpace(m.setup.port.Value()))
	if err != nil || port < 1 || port > 65535 {
		m.setup.errMsg = i18n.T("setup.err.port")
		m.setup.focus = fieldPort
		m.setup.syncFocus()
		return m, nil
	}
	user := strings.TrimSpace(m.setup.user.Value())
	if user == "" {
		m.setup.errMsg = i18n.T("setup.err.user")
		m.setup.focus = fieldUser
		m.setup.syncFocus()
		return m, nil
	}
	pass := m.setup.pass.Value()
	if m.setup.editID == 0 && pass == "" {
		m.setup.errMsg = i18n.T("setup.err.pass")
		m.setup.focus = fieldPass
		m.setup.syncFocus()
		return m, nil
	}

	srv := store.Server{
		ID:          m.setup.editID,
		Name:        strings.TrimSpace(m.setup.name.Value()),
		Host:        host,
		Port:        port,
		UseHTTPS:    m.setup.useHTTPS,
		InsecureTLS: true,
		Username:    user,
		Password:    pass,
	}
	id, err := m.store.SaveServer(srv)
	if err != nil {
		m.setup.errMsg = ui.Sanitize(err.Error())
		return m, nil
	}

	srvs, err := m.store.ListServers()
	if err != nil {
		m.setup.errMsg = ui.Sanitize(err.Error())
		return m, nil
	}
	m.servers = srvs
	var savedSrv store.Server
	for i, s := range m.servers {
		if s.ID == id {
			m.selectedSrv = i
			savedSrv = s
			break
		}
	}

	// If this server has no monitored services yet (e.g. newly added),
	// open the Service Picker immediately so the user can choose which services to control.
	mons, _ := m.store.ListMonitored(savedSrv.ID)
	if len(mons) == 0 && savedSrv.ID > 0 {
		return m.openPicker(savedSrv)
	}

	m.mode = viewMain
	m.cursor = 0
	m.offset = 0
	m.filterInput.SetValue("")
	return m.triggerDashboardRefresh()
}

func (m Model) viewSetup() string {
	r := m.theme.R
	cardW := min(56, max(m.width-4, 34))

	titleKey := "setup.title"
	if m.setup.editID > 0 {
		titleKey = "setup.title_edit"
	}

	renderInput := func(zoneID, label string, focused bool, content string) string {
		lblColor := lipgloss.Color("#777777")
		bColor := lipgloss.Color("#444444")
		prefix := "  "
		if focused {
			lblColor = lipgloss.Color(ui.DefaultAccent)
			bColor = lipgloss.Color(ui.DefaultAccent)
			prefix = "▸ "
		}
		lbl := r.NewStyle().Foreground(lblColor).Render(prefix + label)
		box := r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(bColor).
			Width(cardW-6).
			Padding(0, 1).
			Render(content)
		return m.zones.Mark(zoneID, lbl+"\n"+box)
	}

	check := "[ ]"
	if m.setup.useHTTPS {
		check = "[x]"
	}
	httpsSt := r.NewStyle().Foreground(lipgloss.Color(ui.ColorMuted))
	if m.setup.focus == fieldHTTPS {
		httpsSt = r.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent)).Bold(true)
	}
	httpsRow := m.zones.Mark("setup-https", httpsSt.Render("  "+check+" "+i18n.T("setup.field.https")))

	saveSt := m.theme.Button
	if m.setup.focus == fieldSave {
		saveSt = m.theme.ButtonPri
	}
	btns := m.zones.Mark("setup-save", saveSt.Render(" "+i18n.T("setup.btn.save")+" "))
	if m.hasCancelForm {
		cancelSt := m.theme.ButtonOff
		if m.setup.focus == fieldCancel {
			cancelSt = m.theme.ButtonErr
		}
		btns += "  " + m.zones.Mark("setup-cancel", cancelSt.Render(" "+i18n.T("setup.btn.cancel")+" "))
	}

	parts := []string{
		m.theme.Title.Render(" "+i18n.T("app.title")+" ") + "  " + r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Render(i18n.T(titleKey)),
		m.theme.Muted.Render(i18n.T("setup.subtitle")),
		"",
		renderInput("setup-name", i18n.T("setup.field.name"), m.setup.focus == fieldName, m.setup.name.View()),
		renderInput("setup-host", i18n.T("setup.field.host"), m.setup.focus == fieldHost, m.setup.host.View()),
		renderInput("setup-port", i18n.T("setup.field.port"), m.setup.focus == fieldPort, m.setup.port.View()),
		renderInput("setup-user", i18n.T("setup.field.user"), m.setup.focus == fieldUser, m.setup.user.View()),
		renderInput("setup-pass", i18n.T("setup.field.pass"), m.setup.focus == fieldPass, m.setup.pass.View()),
		httpsRow,
		"",
		"  " + btns,
	}
	if m.setup.errMsg != "" {
		parts = append(parts, "", "  "+m.theme.ErrStyle.Render("✕ "+m.setup.errMsg))
	}

	card := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(ui.DefaultAccent)).
		Width(cardW).
		Padding(1, 2).
		Render(strings.Join(parts, "\n"))

	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, card)
}
