package app

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/ui"
)

// --- Bootstrap (First Admin Creation) ---

type bootstrapForm struct {
	user    textinput.Model
	pass    textinput.Model
	confirm textinput.Model
	focus   int // 0=user, 1=pass, 2=confirm, 3=btn
	errMsg  string
}

func newBootstrapForm(theme ui.Theme) bootstrapForm {
	mk := func(ph string, pw bool) textinput.Model {
		ti := textinput.New()
		ti.Placeholder = ph
		ti.CharLimit = 64
		ti.Width = 34
		ti.Prompt = ""
		ti.TextStyle = theme.R.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Bold(true)
		ti.PlaceholderStyle = theme.R.NewStyle().Foreground(lipgloss.Color("#555555"))
		ti.Cursor.Style = theme.R.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent))
		if pw {
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '•'
		}
		return ti
	}
	f := bootstrapForm{
		user:    mk(i18n.T("auth.placeholder.user"), false),
		pass:    mk(i18n.T("auth.placeholder.pass_min"), true),
		confirm: mk(i18n.T("auth.placeholder.confirm"), true),
		focus:   0,
	}
	f.syncFocus()
	return f
}

func (f *bootstrapForm) syncFocus() {
	f.user.Blur()
	f.pass.Blur()
	f.confirm.Blur()
	switch f.focus {
	case 0:
		f.user.Focus()
	case 1:
		f.pass.Focus()
	case 2:
		f.confirm.Focus()
	}
}

func (f bootstrapForm) updateInputs(msg tea.Msg) (bootstrapForm, tea.Cmd) {
	var cmd tea.Cmd
	switch f.focus {
	case 0:
		f.user, cmd = f.user.Update(msg)
	case 1:
		f.pass, cmd = f.pass.Update(msg)
	case 2:
		f.confirm, cmd = f.confirm.Update(msg)
	}
	return f, cmd
}

func (m Model) updateBootstrapKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "tab", "down":
		m.bootstrap.focus = (m.bootstrap.focus + 1) % 4
		m.bootstrap.syncFocus()
		return m, nil
	case "shift+tab", "up":
		m.bootstrap.focus = (m.bootstrap.focus + 3) % 4
		m.bootstrap.syncFocus()
		return m, nil
	case "enter":
		if m.bootstrap.focus < 2 {
			m.bootstrap.focus++
			m.bootstrap.syncFocus()
			return m, nil
		}
		return m.submitBootstrap()
	}
	var cmd tea.Cmd
	m.bootstrap, cmd = m.bootstrap.updateInputs(msg)
	return m, cmd
}

func (m Model) updateBootstrapMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	switch {
	case m.zones.Get("boot-user").InBounds(msg):
		m.bootstrap.focus = 0
		m.bootstrap.syncFocus()
	case m.zones.Get("boot-pass").InBounds(msg):
		m.bootstrap.focus = 1
		m.bootstrap.syncFocus()
	case m.zones.Get("boot-confirm").InBounds(msg):
		m.bootstrap.focus = 2
		m.bootstrap.syncFocus()
	case m.zones.Get("boot-submit").InBounds(msg):
		return m.submitBootstrap()
	}
	return m, nil
}

func (m Model) submitBootstrap() (Model, tea.Cmd) {
	u := strings.TrimSpace(m.bootstrap.user.Value())
	p := m.bootstrap.pass.Value()
	c := m.bootstrap.confirm.Value()
	if u == "" {
		m.bootstrap.errMsg = i18n.T("auth.err.user_required")
		m.bootstrap.focus = 0
		m.bootstrap.syncFocus()
		return m, nil
	}
	if len(p) < 6 {
		m.bootstrap.errMsg = i18n.T("auth.err.pass_short")
		m.bootstrap.focus = 1
		m.bootstrap.syncFocus()
		return m, nil
	}
	if p != c {
		m.bootstrap.errMsg = i18n.T("auth.err.pass_mismatch")
		m.bootstrap.focus = 2
		m.bootstrap.syncFocus()
		return m, nil
	}

	id, err := m.store.CreateUser(u, p, true, nil)
	if err != nil {
		m.bootstrap.errMsg = ui.Sanitize(err.Error())
		return m, nil
	}
	principal, err := m.store.LoadPrincipal(id)
	if err != nil {
		m.bootstrap.errMsg = ui.Sanitize(err.Error())
		return m, nil
	}
	return m.finishAuthentication(principal)
}

func (m Model) viewBootstrap() string {
	r := m.theme.R
	cardW := min(54, max(m.width-4, 34))

	renderField := func(zoneID, label string, focused bool, content string) string {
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

	btnSt := m.theme.Button
	if m.bootstrap.focus == 3 {
		btnSt = m.theme.ButtonPri
	}
	btn := m.zones.Mark("boot-submit", btnSt.Render(" "+i18n.T("auth.bootstrap.btn")+" "))

	parts := []string{
		m.theme.Title.Render(" "+i18n.T("app.title")+" ") + "  " + r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Render(i18n.T("auth.bootstrap.title")),
		m.theme.Muted.Render(i18n.T("auth.bootstrap.subtitle")),
		"",
		renderField("boot-user", i18n.T("auth.field.user"), m.bootstrap.focus == 0, m.bootstrap.user.View()),
		renderField("boot-pass", i18n.T("auth.field.pass"), m.bootstrap.focus == 1, m.bootstrap.pass.View()),
		renderField("boot-confirm", i18n.T("auth.field.confirm"), m.bootstrap.focus == 2, m.bootstrap.confirm.View()),
		"",
		"  " + btn,
	}
	if m.bootstrap.errMsg != "" {
		parts = append(parts, "", "  "+m.theme.ErrStyle.Render("✕ "+m.bootstrap.errMsg))
	}

	card := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(ui.DefaultAccent)).
		Width(cardW).
		Padding(1, 2).
		Render(strings.Join(parts, "\n"))

	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, card)
}

// --- Login Screen ---

type loginForm struct {
	user   textinput.Model
	pass   textinput.Model
	focus  int // 0=user, 1=pass, 2=enter, 3=quit
	errMsg string
}

func newLoginForm(theme ui.Theme) loginForm {
	mk := func(ph string, pw bool) textinput.Model {
		ti := textinput.New()
		ti.Placeholder = ph
		ti.CharLimit = 64
		ti.Width = 34
		ti.Prompt = ""
		ti.TextStyle = theme.R.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Bold(true)
		ti.PlaceholderStyle = theme.R.NewStyle().Foreground(lipgloss.Color("#555555"))
		ti.Cursor.Style = theme.R.NewStyle().Foreground(lipgloss.Color(ui.DefaultAccent))
		if pw {
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '•'
		}
		return ti
	}
	f := loginForm{
		user:  mk(i18n.T("auth.placeholder.user"), false),
		pass:  mk(i18n.T("auth.placeholder.pass"), true),
		focus: 0,
	}
	f.syncFocus()
	return f
}

func (f *loginForm) syncFocus() {
	f.user.Blur()
	f.pass.Blur()
	switch f.focus {
	case 0:
		f.user.Focus()
	case 1:
		f.pass.Focus()
	}
}

func (f loginForm) updateInputs(msg tea.Msg) (loginForm, tea.Cmd) {
	var cmd tea.Cmd
	switch f.focus {
	case 0:
		f.user, cmd = f.user.Update(msg)
	case 1:
		f.pass, cmd = f.pass.Update(msg)
	}
	return f, cmd
}

func (m Model) updateLoginKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "tab", "down":
		m.login.focus = (m.login.focus + 1) % 4
		m.login.syncFocus()
		return m, nil
	case "shift+tab", "up":
		m.login.focus = (m.login.focus + 3) % 4
		m.login.syncFocus()
		return m, nil
	case "esc":
		return m, tea.Quit
	case "enter":
		switch m.login.focus {
		case 0:
			m.login.focus = 1
			m.login.syncFocus()
			return m, nil
		case 3:
			return m, tea.Quit
		default:
			return m.submitLogin()
		}
	}
	var cmd tea.Cmd
	m.login, cmd = m.login.updateInputs(msg)
	return m, cmd
}

func (m Model) updateLoginMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	switch {
	case m.zones.Get("login-user").InBounds(msg):
		m.login.focus = 0
		m.login.syncFocus()
	case m.zones.Get("login-pass").InBounds(msg):
		m.login.focus = 1
		m.login.syncFocus()
	case m.zones.Get("login-submit").InBounds(msg):
		return m.submitLogin()
	case m.zones.Get("login-quit").InBounds(msg):
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) submitLogin() (Model, tea.Cmd) {
	u := strings.TrimSpace(m.login.user.Value())
	p := m.login.pass.Value()
	if u == "" || p == "" {
		m.login.errMsg = i18n.T("auth.err.invalid")
		return m, nil
	}
	principal, err := m.store.Authenticate(u, p)
	if err != nil {
		m.login.errMsg = i18n.T("auth.err.invalid")
		m.login.pass.SetValue("")
		return m, nil
	}
	return m.finishAuthentication(principal)
}

func (m Model) viewLogin() string {
	r := m.theme.R
	cardW := min(50, max(m.width-4, 34))

	renderField := func(zoneID, label string, focused bool, content string) string {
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

	enterSt := m.theme.Button
	if m.login.focus == 2 {
		enterSt = m.theme.ButtonPri
	}
	quitSt := m.theme.ButtonOff
	if m.login.focus == 3 {
		quitSt = m.theme.ButtonErr
	}

	btns := m.zones.Mark("login-submit", enterSt.Render(" "+i18n.T("auth.login.btn")+" ")) + "   " +
		m.zones.Mark("login-quit", quitSt.Render(" "+i18n.T("auth.login.quit")+" "))

	parts := []string{
		m.theme.Title.Render(" "+i18n.T("app.title")+" ") + "  " + r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Render(i18n.T("auth.login.title")),
		m.theme.Muted.Render(i18n.T("auth.login.subtitle")),
		"",
		renderField("login-user", i18n.T("auth.field.user"), m.login.focus == 0, m.login.user.View()),
		renderField("login-pass", i18n.T("auth.field.pass"), m.login.focus == 1, m.login.pass.View()),
		"",
		"  " + btns,
	}
	if m.login.errMsg != "" {
		parts = append(parts, "", "  "+m.theme.ErrStyle.Render("✕ "+m.login.errMsg))
	}

	card := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(ui.DefaultAccent)).
		Width(cardW).
		Padding(1, 2).
		Render(strings.Join(parts, "\n"))

	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, card)
}
