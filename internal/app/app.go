// Package app implements the root Bubble Tea model for sentinel, following
// navi's Elm value-semantics architecture and bubblezone mouse hit-testing.
package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/ui"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

type viewMode int

const (
	viewSetup viewMode = iota
	viewMain
)

type modalKind int

const (
	modalNone modalKind = iota
	modalConfirmAction
	modalConfirmDelServer
	modalHelp
)

type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

type servicesLoadedMsg struct {
	opID     int
	serverID int64
	services []winrm.Service
	err      error
}

type actionDoneMsg struct {
	opID        int
	serverID    int64
	serviceName string
	action      winrm.Action
	err         error
}

// Model is the session-scoped Bubble Tea root model.
type Model struct {
	store   *store.Store
	winrm   winrm.Client
	theme   ui.Theme
	zones   *zone.Manager
	sshUser string

	width  int
	height int
	mode   viewMode

	// Servers
	servers       []store.Server
	selectedSrv   int
	setup         setupForm
	hasCancelForm bool

	// Services list
	services []winrm.Service
	filtered []winrm.Service
	cursor   int
	offset   int
	loading  bool
	opID     int

	// Filter
	filtering   bool
	filterInput textinput.Model

	// Modals
	modal         modalKind
	pendingAction winrm.Action
	pendingSvc    string

	// Status & animation
	statusMsg   string
	statusIsErr bool
	animFrame   int
}

// New creates a new session Model. If no servers are configured yet, it opens
// directly on the setup screen (no login screen).
func New(st *store.Store, client winrm.Client, renderer *lipgloss.Renderer, sshUser string) Model {
	theme := ui.NewTheme(renderer)
	zm := zone.New()

	fi := textinput.New()
	fi.Placeholder = "..."
	fi.CharLimit = 80
	fi.Width = 32
	fi.Prompt = "/ "
	fi.TextStyle = theme.R.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Bold(true)
	fi.PlaceholderStyle = theme.R.NewStyle().Foreground(lipgloss.Color("#555555"))

	m := Model{
		store:       st,
		winrm:       client,
		theme:       theme,
		zones:       zm,
		sshUser:     sshUser,
		width:       104,
		height:      30,
		filterInput: fi,
	}

	srvs, err := st.ListServers()
	if err != nil {
		m.statusMsg = i18n.T("status.error", "err", ui.Sanitize(err.Error()))
		m.statusIsErr = true
	}
	m.servers = srvs

	if len(m.servers) == 0 {
		m.mode = viewSetup
		m.setup = newSetupForm(theme, nil)
		m.hasCancelForm = false
	} else {
		m.mode = viewMain
		m.selectedSrv = 0
	}
	return m
}

// Close releases the session's bubblezone manager.
func (m Model) Close() {
	if m.zones != nil {
		m.zones.Close()
	}
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{textinput.Blink, tickCmd()}
	if m.mode == viewMain && len(m.servers) > 0 {
		m.loading = true
		cmds = append(cmds, m.fetchServicesCmd(m.opID, m.servers[m.selectedSrv]))
	}
	return tea.Batch(cmds...)
}

func (m Model) currentServer() (store.Server, bool) {
	if m.selectedSrv < 0 || m.selectedSrv >= len(m.servers) {
		return store.Server{}, false
	}
	return m.servers[m.selectedSrv], true
}

func (m Model) currentService() (winrm.Service, bool) {
	if m.cursor < 0 || m.cursor >= len(m.filtered) {
		return winrm.Service{}, false
	}
	return m.filtered[m.cursor], true
}

func (m Model) fetchServicesCmd(opID int, srv store.Server) tea.Cmd {
	client := m.winrm
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		svcs, err := client.ListServices(ctx, srv)
		return servicesLoadedMsg{
			opID:     opID,
			serverID: srv.ID,
			services: svcs,
			err:      err,
		}
	}
}

func (m Model) controlServiceCmd(opID int, srv store.Server, serviceName string, action winrm.Action) tea.Cmd {
	client := m.winrm
	st := m.store
	sshUser := m.sshUser
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := client.ControlService(ctx, srv, serviceName, action)
		detail := "ok"
		if err != nil {
			detail = err.Error()
		}
		if st != nil {
			st.LogAction(srv.ID, sshUser, serviceName, string(action), err == nil, detail)
		}
		return actionDoneMsg{
			opID:        opID,
			serverID:    srv.ID,
			serviceName: serviceName,
			action:      action,
			err:         err,
		}
	}
}

func (m *Model) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(m.filterInput.Value()))
	if q == "" {
		m.filtered = append([]winrm.Service(nil), m.services...)
	} else {
		out := make([]winrm.Service, 0, len(m.services))
		for _, s := range m.services {
			if strings.Contains(strings.ToLower(s.Name), q) ||
				strings.Contains(strings.ToLower(s.DisplayName), q) ||
				strings.Contains(strings.ToLower(s.Status), q) {
				out = append(out, s)
			}
		}
		m.filtered = out
	}
	m.clampCursor()
}

func (m Model) listVisibleRows() int {
	// 1 header + 1 toolbar + 1 table header + 1 divider + 2 footer/status
	avail := m.height - 6
	if avail < 3 {
		avail = 3
	}
	return avail
}

func (m *Model) clampCursor() {
	if len(m.filtered) == 0 {
		m.cursor = 0
		m.offset = 0
		return
	}
	if m.cursor >= len(m.filtered) {
		m.cursor = len(m.filtered) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	vis := m.listVisibleRows()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+vis {
		m.offset = m.cursor - vis + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m Model) triggerRefresh() (Model, tea.Cmd) {
	srv, ok := m.currentServer()
	if !ok {
		return m, nil
	}
	m.opID++
	m.loading = true
	m.statusMsg = i18n.T("status.loading", "host", ui.Sanitize(srv.Host))
	m.statusIsErr = false
	return m, m.fetchServicesCmd(m.opID, srv)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		m.animFrame = (m.animFrame + 1) % 12
		return m, tickCmd()

	case tea.WindowSizeMsg:
		m.width = max(msg.Width, 24)
		m.height = max(msg.Height, 10)
		m.clampCursor()
		return m, nil

	case servicesLoadedMsg:
		if msg.opID != m.opID {
			return m, nil // discard stale async result
		}
		m.loading = false
		if msg.err != nil {
			m.services = nil
			m.filtered = nil
			m.statusMsg = i18n.T("status.error", "err", ui.Sanitize(msg.err.Error()))
			m.statusIsErr = true
			return m, nil
		}
		m.services = msg.services
		m.applyFilter()
		if srv, ok := m.currentServer(); ok {
			m.statusMsg = i18n.T("status.loaded", "count", len(m.services), "host", ui.Sanitize(srv.Host))
		}
		m.statusIsErr = false
		return m, nil

	case actionDoneMsg:
		if msg.opID != m.opID {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.statusMsg = i18n.T("status.error", "err", ui.Sanitize(msg.err.Error()))
			m.statusIsErr = true
			return m, nil
		}
		m.statusMsg = i18n.T("status.action_ok", "action", string(msg.action), "service", ui.Sanitize(msg.serviceName))
		m.statusIsErr = false
		// Refresh service statuses right after action completes.
		return m.triggerRefresh()

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.mode == viewSetup {
			return m.updateSetupKey(msg)
		}
		if m.modal != modalNone {
			return m.updateModalKey(msg)
		}
		return m.updateMainKey(msg)

	case tea.MouseMsg:
		if m.mode == viewSetup {
			return m.updateSetupMouse(msg)
		}
		if m.modal != modalNone {
			return m.updateModalMouse(msg)
		}
		return m.updateMainMouse(msg)
	}

	if m.mode == viewSetup {
		var cmd tea.Cmd
		m.setup, cmd = m.setup.updateInputs(msg)
		return m, cmd
	}
	if m.filtering {
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) updateModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.modal {
	case modalHelp:
		if msg.String() == "esc" || msg.String() == "f1" || msg.String() == "enter" || msg.String() == "q" {
			m.modal = modalNone
		}
		return m, nil
	case modalConfirmAction:
		switch msg.String() {
		case "esc", "n":
			m.modal = modalNone
			return m, nil
		case "enter", "y", "s":
			return m.executeConfirmedAction()
		}
	case modalConfirmDelServer:
		switch msg.String() {
		case "esc", "n":
			m.modal = modalNone
			return m, nil
		case "enter", "y", "s":
			return m.executeDeleteServer()
		}
	}
	return m, nil
}

func (m Model) updateModalMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	if m.modal == modalHelp {
		m.modal = modalNone
		return m, nil
	}
	if m.zones.Get("modal-ok").InBounds(msg) {
		if m.modal == modalConfirmAction {
			return m.executeConfirmedAction()
		}
		if m.modal == modalConfirmDelServer {
			return m.executeDeleteServer()
		}
	}
	if m.zones.Get("modal-cancel").InBounds(msg) {
		m.modal = modalNone
	}
	return m, nil
}

func (m Model) executeConfirmedAction() (Model, tea.Cmd) {
	m.modal = modalNone
	srv, ok := m.currentServer()
	if !ok || m.pendingSvc == "" {
		return m, nil
	}
	m.opID++
	m.loading = true
	m.statusMsg = i18n.T("status.executing", "action", string(m.pendingAction), "service", ui.Sanitize(m.pendingSvc))
	m.statusIsErr = false
	return m, m.controlServiceCmd(m.opID, srv, m.pendingSvc, m.pendingAction)
}

func (m Model) executeDeleteServer() (Model, tea.Cmd) {
	m.modal = modalNone
	srv, ok := m.currentServer()
	if !ok {
		return m, nil
	}
	if err := m.store.DeleteServer(srv.ID); err != nil {
		m.statusMsg = i18n.T("status.error", "err", ui.Sanitize(err.Error()))
		m.statusIsErr = true
		return m, nil
	}
	srvs, _ := m.store.ListServers()
	m.servers = srvs
	if len(m.servers) == 0 {
		m.services = nil
		m.filtered = nil
		m.mode = viewSetup
		m.setup = newSetupForm(m.theme, nil)
		m.hasCancelForm = false
		return m, nil
	}
	if m.selectedSrv >= len(m.servers) {
		m.selectedSrv = len(m.servers) - 1
	}
	return m.triggerRefresh()
}

func (m Model) updateMainKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.filtering {
		switch msg.String() {
		case "esc":
			m.filtering = false
			m.filterInput.SetValue("")
			m.filterInput.Blur()
			m.applyFilter()
			return m, nil
		case "enter":
			m.filtering = false
			m.filterInput.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		m.applyFilter()
		return m, cmd
	}

	switch msg.String() {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
			m.clampCursor()
		}
	case "down", "j":
		if m.cursor < len(m.filtered)-1 {
			m.cursor++
			m.clampCursor()
		}
	case "pgup":
		m.cursor -= m.listVisibleRows()
		m.clampCursor()
	case "pgdown":
		m.cursor += m.listVisibleRows()
		m.clampCursor()
	case "home":
		m.cursor = 0
		m.clampCursor()
	case "end":
		m.cursor = len(m.filtered) - 1
		m.clampCursor()
	case "/":
		m.filtering = true
		m.filterInput.Focus()
		return m, nil
	case "esc":
		if m.filterInput.Value() != "" {
			m.filterInput.SetValue("")
			m.applyFilter()
		}
	case "f5":
		return m.triggerRefresh()
	case "f1":
		m.modal = modalHelp
	case "s":
		return m.requestServiceAction(winrm.ActionStart)
	case "x":
		return m.requestServiceAction(winrm.ActionStop)
	case "r":
		return m.requestServiceAction(winrm.ActionRestart)
	case "a":
		m.mode = viewSetup
		m.setup = newSetupForm(m.theme, nil)
		m.hasCancelForm = true
	case "e":
		if srv, ok := m.currentServer(); ok {
			m.mode = viewSetup
			m.setup = newSetupForm(m.theme, &srv)
			m.hasCancelForm = true
		}
	}
	return m, nil
}

func (m Model) requestServiceAction(action winrm.Action) (Model, tea.Cmd) {
	svc, ok := m.currentService()
	if !ok {
		return m, nil
	}
	m.pendingAction = action
	m.pendingSvc = svc.Name
	if action == winrm.ActionStart {
		// Start executes directly; Stop and Restart ask for confirmation.
		return m.executeConfirmedAction()
	}
	m.modal = modalConfirmAction
	return m, nil
}

func (m Model) updateMainMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button == tea.MouseButtonWheelUp {
		if m.cursor > 0 {
			m.cursor--
			m.clampCursor()
		}
		return m, nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		if m.cursor < len(m.filtered)-1 {
			m.cursor++
			m.clampCursor()
		}
		return m, nil
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	// Toolbar buttons
	switch {
	case m.zones.Get("btn-start").InBounds(msg):
		return m.requestServiceAction(winrm.ActionStart)
	case m.zones.Get("btn-stop").InBounds(msg):
		return m.requestServiceAction(winrm.ActionStop)
	case m.zones.Get("btn-restart").InBounds(msg):
		return m.requestServiceAction(winrm.ActionRestart)
	case m.zones.Get("btn-refresh").InBounds(msg):
		return m.triggerRefresh()
	case m.zones.Get("btn-filter").InBounds(msg):
		m.filtering = true
		m.filterInput.Focus()
		return m, nil
	case m.zones.Get("btn-help").InBounds(msg):
		m.modal = modalHelp
		return m, nil
	case m.zones.Get("srv-add").InBounds(msg):
		m.mode = viewSetup
		m.setup = newSetupForm(m.theme, nil)
		m.hasCancelForm = true
		return m, nil
	case m.zones.Get("srv-edit").InBounds(msg):
		if srv, ok := m.currentServer(); ok {
			m.mode = viewSetup
			m.setup = newSetupForm(m.theme, &srv)
			m.hasCancelForm = true
		}
		return m, nil
	case m.zones.Get("srv-del").InBounds(msg):
		if _, ok := m.currentServer(); ok {
			m.modal = modalConfirmDelServer
		}
		return m, nil
	}

	// Sidebar server selection
	for i := range m.servers {
		if m.zones.Get(fmt.Sprintf("srv-%d", i)).InBounds(msg) {
			if i != m.selectedSrv {
				m.selectedSrv = i
				m.cursor = 0
				m.offset = 0
				m.filterInput.SetValue("")
				return m.triggerRefresh()
			}
			return m, nil
		}
	}

	// Service row click
	vis := m.listVisibleRows()
	for i := 0; i < vis; i++ {
		idx := m.offset + i
		if idx >= len(m.filtered) {
			break
		}
		if m.zones.Get(fmt.Sprintf("svc-%d", idx)).InBounds(msg) {
			m.cursor = idx
			return m, nil
		}
	}

	return m, nil
}
