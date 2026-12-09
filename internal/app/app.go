// Package app implements the root Bubble Tea model for sentinel, following
// navi's Elm value-semantics architecture and bubblezone mouse hit-testing.
package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
	"github.com/robertocjunior/sentinel/internal/auth"
	"github.com/robertocjunior/sentinel/internal/deps"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/ui"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

type viewMode int

const (
	viewBootstrap viewMode = iota
	viewLogin
	viewSetup
	viewMain
	viewPicker
	viewAdmin
)

type paneFocus int

const (
	paneServices paneFocus = iota
	paneSidebar
)

type modalKind int

const (
	modalNone modalKind = iota
	modalConfirmAction
	modalConfirmDelServer
	modalHelp
	modalDeps
)

type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

// dashboardRow represents a monitored service from a specific Windows server
// displayed on the unified main screen.
type dashboardRow struct {
	Server  store.Server
	Service winrm.Service
	Err     string
}

type dashboardLoadedMsg struct {
	opID int
	rows []dashboardRow
	errs int
}

type pickerLoadedMsg struct {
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

	// Auth & RBAC
	principal *auth.Principal
	bootstrap bootstrapForm
	login     loginForm
	admin     adminState
	deps      depsState

	// Servers (-1 in selectedSrv means "All Servers" unified view)
	servers       []store.Server
	selectedSrv   int
	setup         setupForm
	hasCancelForm bool

	// Main dashboard (monitored services only)
	focus    paneFocus
	menu     *contextMenu
	rows     []dashboardRow
	filtered []dashboardRow
	cursor   int
	offset   int
	loading  bool
	opID     int

	// Service picker (per-server selection screen)
	picker pickerState

	// Filter (main screen)
	filtering   bool
	filterInput textinput.Model

	// Modals
	modal         modalKind
	pendingAction winrm.Action
	pendingRow    dashboardRow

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
		width:       108,
		height:      30,
		selectedSrv: -1, // Unified view across all servers by default
		filterInput: fi,
	}

	userCount, err := st.CountUsers()
	if err != nil {
		m.statusMsg = i18n.T("status.error", "err", ui.Sanitize(err.Error()))
		m.statusIsErr = true
	}
	if userCount == 0 {
		m.mode = viewBootstrap
		m.bootstrap = newBootstrapForm(theme)
	} else {
		m.mode = viewLogin
		m.login = newLoginForm(theme)
	}
	return m
}

func (m Model) finishAuthentication(p *auth.Principal) (Model, tea.Cmd) {
	m.principal = p
	srvs, err := m.store.ListServers()
	if err != nil {
		m.statusMsg = i18n.T("status.error", "err", ui.Sanitize(err.Error()))
		m.statusIsErr = true
	}
	m.servers = srvs

	if len(m.servers) == 0 && p.Can(auth.PermConfigServers) {
		m.mode = viewSetup
		m.setup = newSetupForm(m.theme, nil)
		m.hasCancelForm = false
		return m, nil
	}
	m.mode = viewMain
	m.selectedSrv = -1
	return m.triggerDashboardRefresh()
}

func (m Model) doLogout() Model {
	m.principal = nil
	m.rows = nil
	m.filtered = nil
	m.modal = modalNone
	m.filtering = false
	m.mode = viewLogin
	m.login = newLoginForm(m.theme)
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
		m, refreshCmd := m.triggerDashboardRefresh()
		if refreshCmd != nil {
			cmds = append(cmds, refreshCmd)
		}
		_ = m
	}
	return tea.Batch(cmds...)
}

func (m Model) activeServerForEdit() (store.Server, bool) {
	if m.selectedSrv >= 0 && m.selectedSrv < len(m.servers) {
		return m.servers[m.selectedSrv], true
	}
	if row, ok := m.currentRow(); ok {
		return row.Server, true
	}
	if len(m.servers) > 0 {
		return m.servers[0], true
	}
	return store.Server{}, false
}

func (m Model) currentRow() (dashboardRow, bool) {
	if m.cursor < 0 || m.cursor >= len(m.filtered) {
		return dashboardRow{}, false
	}
	return m.filtered[m.cursor], true
}

// triggerDashboardRefresh queries only the selected monitored services across
// either all servers (selectedSrv == -1) or the chosen server.
func (m Model) triggerDashboardRefresh() (Model, tea.Cmd) {
	if len(m.servers) == 0 {
		m.rows = nil
		m.filtered = nil
		m.loading = false
		return m, nil
	}

	var targetServers []store.Server
	if m.selectedSrv >= 0 && m.selectedSrv < len(m.servers) {
		targetServers = []store.Server{m.servers[m.selectedSrv]}
	} else {
		targetServers = append([]store.Server(nil), m.servers...)
	}

	// Build map of serverID -> monitored services from SQLite
	type serverJob struct {
		srv       store.Server
		monitored []store.MonitoredService
	}
	var jobs []serverJob
	totalMonitored := 0
	for _, srv := range targetServers {
		mons, err := m.store.ListMonitored(srv.ID)
		if err != nil || len(mons) == 0 {
			continue
		}
		jobs = append(jobs, serverJob{srv: srv, monitored: mons})
		totalMonitored += len(mons)
	}

	if totalMonitored == 0 {
		m.opID++
		m.loading = false
		m.rows = nil
		m.filtered = nil
		m.statusMsg = i18n.T("status.no_monitored")
		m.statusIsErr = false
		return m, nil
	}

	m.opID++
	opID := m.opID
	m.loading = true
	m.statusMsg = i18n.T("status.loading_dashboard", "count", totalMonitored)
	m.statusIsErr = false
	client := m.winrm

	cmd := func() tea.Msg {
		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			allRows []dashboardRow
			errCnt  int
		)

		for _, j := range jobs {
			wg.Add(1)
			go func(job serverJob) {
				defer wg.Done()
				names := make([]string, len(job.monitored))
				for i, ms := range job.monitored {
					names[i] = ms.ServiceName
				}
				ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				defer cancel()

				svcs, err := client.ListSpecificServices(ctx, job.srv, names)
				if err != nil {
					mu.Lock()
					errCnt++
					for _, ms := range job.monitored {
						allRows = append(allRows, dashboardRow{
							Server: job.srv,
							Service: winrm.Service{
								Name:        ms.ServiceName,
								DisplayName: ms.DisplayName,
								Status:      "Offline",
								StartType:   "-",
							},
							Err: err.Error(),
						})
					}
					mu.Unlock()
					return
				}

				byName := make(map[string]winrm.Service, len(svcs))
				for _, s := range svcs {
					byName[strings.ToLower(s.Name)] = s
				}

				mu.Lock()
				for _, ms := range job.monitored {
					if live, ok := byName[strings.ToLower(ms.ServiceName)]; ok {
						allRows = append(allRows, dashboardRow{Server: job.srv, Service: live})
					} else {
						allRows = append(allRows, dashboardRow{
							Server: job.srv,
							Service: winrm.Service{
								Name:        ms.ServiceName,
								DisplayName: ms.DisplayName,
								Status:      "NotFound",
								StartType:   "-",
							},
						})
					}
				}
				mu.Unlock()
			}(j)
		}
		wg.Wait()

		sort.Slice(allRows, func(i, j int) bool {
			li := strings.ToLower(allRows[i].Server.DisplayLabel())
			lj := strings.ToLower(allRows[j].Server.DisplayLabel())
			if li != lj {
				return li < lj
			}
			return strings.ToLower(allRows[i].Service.Name) < strings.ToLower(allRows[j].Service.Name)
		})

		return dashboardLoadedMsg{opID: opID, rows: allRows, errs: errCnt}
	}

	return m, cmd
}

func (m Model) controlServiceCmd(opID int, srv store.Server, serviceName string, action winrm.Action) tea.Cmd {
	client := m.winrm
	st := m.store
	actor := m.sshUser
	if m.principal != nil && m.principal.Username != "" {
		actor = m.principal.Username
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// Enforce cross-server / local dependency rules before executing WinRM action.
		if depErr := deps.CheckAction(ctx, st, client, srv, serviceName, action); depErr != nil {
			if st != nil {
				st.LogAction(srv.ID, actor, serviceName, string(action), false, depErr.Error())
			}
			return actionDoneMsg{
				opID:        opID,
				serverID:    srv.ID,
				serviceName: serviceName,
				action:      action,
				err:         depErr,
			}
		}

		err := client.ControlService(ctx, srv, serviceName, action)
		detail := "ok"
		if err != nil {
			detail = err.Error()
		}
		if st != nil {
			st.LogAction(srv.ID, actor, serviceName, string(action), err == nil, detail)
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
		m.filtered = append([]dashboardRow(nil), m.rows...)
	} else {
		out := make([]dashboardRow, 0, len(m.rows))
		for _, r := range m.rows {
			if strings.Contains(strings.ToLower(r.Server.DisplayLabel()), q) ||
				strings.Contains(strings.ToLower(r.Service.Name), q) ||
				strings.Contains(strings.ToLower(r.Service.DisplayName), q) ||
				strings.Contains(strings.ToLower(r.Service.Status), q) {
				out = append(out, r)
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

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		m.animFrame = (m.animFrame + 1) % 12
		return m, tickCmd()

	case tea.WindowSizeMsg:
		m.width = max(msg.Width, 24)
		m.height = max(msg.Height, 10)
		m.clampCursor()
		m.picker.clamp(m.pickerVisibleRows())
		return m, nil

	case dashboardLoadedMsg:
		if msg.opID != m.opID {
			return m, nil
		}
		m.loading = false
		m.rows = msg.rows
		m.applyFilter()
		if msg.errs > 0 {
			m.statusMsg = i18n.T("status.loaded_partial", "count", len(m.rows), "errs", msg.errs)
			m.statusIsErr = true
		} else {
			m.statusMsg = i18n.T("status.loaded_dashboard", "count", len(m.rows))
			m.statusIsErr = false
		}
		return m, nil

	case pickerLoadedMsg:
		if msg.opID != m.opID || m.mode != viewPicker {
			return m, nil
		}
		m.picker.loading = false
		if msg.err != nil {
			m.picker.errMsg = ui.Sanitize(msg.err.Error())
			return m, nil
		}
		m.picker.all = msg.services
		m.picker.applyFilter(m.pickerVisibleRows())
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
		return m.triggerDashboardRefresh()

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.mode {
		case viewBootstrap:
			return m.updateBootstrapKey(msg)
		case viewLogin:
			return m.updateLoginKey(msg)
		case viewSetup:
			return m.updateSetupKey(msg)
		case viewPicker:
			return m.updatePickerKey(msg)
		case viewAdmin:
			return m.updateAdminKey(msg)
		}
		if m.menu != nil {
			return m.updateMenuKey(msg)
		}
		if m.modal == modalDeps {
			return m.updateDepsKey(msg)
		}
		if m.modal != modalNone {
			return m.updateModalKey(msg)
		}
		return m.updateMainKey(msg)

	case tea.MouseMsg:
		switch m.mode {
		case viewBootstrap:
			return m.updateBootstrapMouse(msg)
		case viewLogin:
			return m.updateLoginMouse(msg)
		case viewSetup:
			return m.updateSetupMouse(msg)
		case viewPicker:
			return m.updatePickerMouse(msg)
		case viewAdmin:
			return m.updateAdminMouse(msg)
		}
		if m.menu != nil {
			return m.updateMenuMouse(msg)
		}
		if m.modal == modalDeps {
			return m.updateDepsMouse(msg)
		}
		if m.modal != modalNone {
			return m.updateModalMouse(msg)
		}
		return m.updateMainMouse(msg)
	}

	switch m.mode {
	case viewBootstrap:
		var cmd tea.Cmd
		m.bootstrap, cmd = m.bootstrap.updateInputs(msg)
		return m, cmd
	case viewLogin:
		var cmd tea.Cmd
		m.login, cmd = m.login.updateInputs(msg)
		return m, cmd
	case viewSetup:
		var cmd tea.Cmd
		m.setup, cmd = m.setup.updateInputs(msg)
		return m, cmd
	case viewPicker:
		if m.picker.filtering {
			var cmd tea.Cmd
			m.picker.filterInput, cmd = m.picker.filterInput.Update(msg)
			return m, cmd
		}
	case viewAdmin:
		if m.admin.sub == adminEditUser {
			var cmd tea.Cmd
			if m.admin.uFocus == 0 {
				m.admin.uName, cmd = m.admin.uName.Update(msg)
			} else {
				m.admin.uPass, cmd = m.admin.uPass.Update(msg)
			}
			return m, cmd
		}
		if m.admin.sub == adminEditGroup {
			var cmd tea.Cmd
			if m.admin.gFocus == 0 {
				m.admin.gName, cmd = m.admin.gName.Update(msg)
			} else {
				m.admin.gDesc, cmd = m.admin.gDesc.Update(msg)
			}
			return m, cmd
		}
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
	if m.pendingRow.Service.Name == "" {
		return m, nil
	}
	m.opID++
	m.loading = true
	m.statusMsg = i18n.T("status.executing", "action", string(m.pendingAction), "service", ui.Sanitize(m.pendingRow.Service.Name))
	m.statusIsErr = false
	return m, m.controlServiceCmd(m.opID, m.pendingRow.Server, m.pendingRow.Service.Name, m.pendingAction)
}

func (m Model) executeDeleteServer() (Model, tea.Cmd) {
	m.modal = modalNone
	srv, ok := m.activeServerForEdit()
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
		m.rows = nil
		m.filtered = nil
		m.mode = viewSetup
		m.setup = newSetupForm(m.theme, nil)
		m.hasCancelForm = false
		return m, nil
	}
	m.selectedSrv = -1
	return m.triggerDashboardRefresh()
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
	case "tab":
		if m.focus == paneServices {
			m.focus = paneSidebar
		} else {
			m.focus = paneServices
		}
	case "enter":
		if m.focus == paneServices {
			return m.openServiceContextMenu(min(m.width/3, 30), min(m.cursor-m.offset+4, m.height-10)), nil
		}
		return m.openServerContextMenu(6, min(m.selectedSrv+5, m.height-10)), nil
	case "up", "k":
		if m.focus == paneSidebar {
			if m.selectedSrv > -1 {
				m.selectedSrv--
				m.cursor = 0
				m.offset = 0
				return m.triggerDashboardRefresh()
			}
			return m, nil
		}
		if m.cursor > 0 {
			m.cursor--
			m.clampCursor()
		}
	case "down", "j":
		if m.focus == paneSidebar {
			if m.selectedSrv < len(m.servers)-1 {
				m.selectedSrv++
				m.cursor = 0
				m.offset = 0
				return m.triggerDashboardRefresh()
			}
			return m, nil
		}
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
		return m.triggerDashboardRefresh()
	case "f1":
		m.modal = modalHelp
	case "s":
		return m.requestServiceAction(winrm.ActionStart)
	case "x":
		return m.requestServiceAction(winrm.ActionStop)
	case "r":
		return m.requestServiceAction(winrm.ActionRestart)
	case "m":
		if !m.principal.Can(auth.PermConfigServices) {
			m.statusMsg = i18n.T("auth.err.denied")
			m.statusIsErr = true
			return m, nil
		}
		if srv, ok := m.activeServerForEdit(); ok {
			return m.openPicker(srv)
		}
	case "u":
		return m.openAdmin(), nil
	case "g":
		return m.openDeps(), nil
	case "a":
		if !m.principal.Can(auth.PermConfigServers) {
			m.statusMsg = i18n.T("auth.err.denied")
			m.statusIsErr = true
			return m, nil
		}
		m.mode = viewSetup
		m.setup = newSetupForm(m.theme, nil)
		m.hasCancelForm = true
	case "e":
		if !m.principal.Can(auth.PermConfigServers) {
			m.statusMsg = i18n.T("auth.err.denied")
			m.statusIsErr = true
			return m, nil
		}
		if srv, ok := m.activeServerForEdit(); ok {
			m.mode = viewSetup
			m.setup = newSetupForm(m.theme, &srv)
			m.hasCancelForm = true
		}
	}
	return m, nil
}

func (m Model) requestServiceAction(action winrm.Action) (Model, tea.Cmd) {
	var need string
	switch action {
	case winrm.ActionStart:
		need = auth.PermServiceStart
	case winrm.ActionStop:
		need = auth.PermServiceStop
	case winrm.ActionRestart:
		need = auth.PermServiceRestart
	}
	if !m.principal.Can(need) {
		m.statusMsg = i18n.T("auth.err.denied")
		m.statusIsErr = true
		return m, nil
	}
	row, ok := m.currentRow()
	if !ok {
		return m, nil
	}
	m.pendingAction = action
	m.pendingRow = row
	if action == winrm.ActionStart {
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
	if msg.Action != tea.MouseActionPress {
		return m, nil
	}

	// Right-click opens context menu on service row or sidebar server (navi style)
	if msg.Button == tea.MouseButtonRight {
		vis := m.listVisibleRows()
		for i := 0; i < vis; i++ {
			idx := m.offset + i
			if idx >= len(m.filtered) {
				break
			}
			if m.zones.Get(fmt.Sprintf("svc-%d", idx)).InBounds(msg) {
				m.focus = paneServices
				m.cursor = idx
				return m.openServiceContextMenu(msg.X, msg.Y), nil
			}
		}
		for i := range m.servers {
			if m.zones.Get(fmt.Sprintf("srv-%d", i)).InBounds(msg) {
				m.focus = paneSidebar
				m.selectedSrv = i
				return m.openServerContextMenu(msg.X, msg.Y), nil
			}
		}
		return m, nil
	}

	if msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	// Header subtle action links
	switch {
	case m.zones.Get("btn-pick").InBounds(msg):
		if !m.principal.Can(auth.PermConfigServices) {
			m.statusMsg = i18n.T("auth.err.denied")
			m.statusIsErr = true
			return m, nil
		}
		if srv, ok := m.activeServerForEdit(); ok {
			return m.openPicker(srv)
		}
		return m, nil
	case m.zones.Get("btn-admin").InBounds(msg):
		return m.openAdmin(), nil
	case m.zones.Get("btn-deps").InBounds(msg):
		return m.openDeps(), nil
	case m.zones.Get("btn-logout").InBounds(msg):
		return m.doLogout(), nil
	case m.zones.Get("btn-refresh").InBounds(msg):
		return m.triggerDashboardRefresh()
	case m.zones.Get("btn-filter").InBounds(msg):
		m.filtering = true
		m.filterInput.Focus()
		return m, nil
	case m.zones.Get("btn-help").InBounds(msg):
		m.modal = modalHelp
		return m, nil
	case m.zones.Get("srv-all").InBounds(msg):
		m.focus = paneSidebar
		if m.selectedSrv != -1 {
			m.selectedSrv = -1
			m.cursor = 0
			m.offset = 0
			return m.triggerDashboardRefresh()
		}
		return m, nil
	case m.zones.Get("srv-add").InBounds(msg):
		if !m.principal.Can(auth.PermConfigServers) {
			m.statusMsg = i18n.T("auth.err.denied")
			m.statusIsErr = true
			return m, nil
		}
		m.mode = viewSetup
		m.setup = newSetupForm(m.theme, nil)
		m.hasCancelForm = true
		return m, nil
	}

	// Sidebar server selection
	for i := range m.servers {
		if m.zones.Get(fmt.Sprintf("srv-%d", i)).InBounds(msg) {
			m.focus = paneSidebar
			if i != m.selectedSrv {
				m.selectedSrv = i
				m.cursor = 0
				m.offset = 0
				return m.triggerDashboardRefresh()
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
			m.focus = paneServices
			m.cursor = idx
			return m, nil
		}
	}

	return m, nil
}
