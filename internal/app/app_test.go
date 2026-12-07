package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/robertocjunior/sentinel/internal/auth"
	"github.com/robertocjunior/sentinel/internal/crypto"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

type mockWinRM struct {
	services []winrm.Service
	actions  []string
}

func (m *mockWinRM) ListServices(_ context.Context, _ store.Server) ([]winrm.Service, error) {
	return append([]winrm.Service(nil), m.services...), nil
}

func (m *mockWinRM) ListSpecificServices(_ context.Context, _ store.Server, names []string) ([]winrm.Service, error) {
	want := map[string]bool{}
	for _, n := range names {
		want[strings.ToLower(n)] = true
	}
	var out []winrm.Service
	for _, s := range m.services {
		if want[strings.ToLower(s.Name)] {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *mockWinRM) ControlService(_ context.Context, _ store.Server, name string, action winrm.Action) error {
	m.actions = append(m.actions, string(action)+":"+name)
	return nil
}

func TestBootstrapSetupPickerDashboardAndRBAC(t *testing.T) {
	_ = i18n.Init("pt-BR")
	tmp := t.TempDir()
	key, err := crypto.LoadOrCreateKey("", filepath.Join(tmp, "master.key"))
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	box, _ := crypto.NewBox(key)
	st, err := store.Open(filepath.Join(tmp, "sentinel.db"), box)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer st.Close()

	mock := &mockWinRM{
		services: []winrm.Service{
			{Name: "AppServer", DisplayName: "TOTVS AppServer", Status: "Running", StartType: "Automatic"},
			{Name: "Spooler", DisplayName: "Print Spooler", Status: "Running", StartType: "Automatic"},
			{Name: "wuauserv", DisplayName: "Windows Update", Status: "Stopped", StartType: "Manual"},
		},
	}

	m := New(st, mock, nil, "tester")
	defer m.Close()

	// 1. First run with no users -> opens bootstrap screen.
	if m.mode != viewBootstrap {
		t.Fatalf("expected viewBootstrap on empty DB, got %v", m.mode)
	}
	m.bootstrap.user.SetValue("admin")
	m.bootstrap.pass.SetValue("Admin123!")
	m.bootstrap.confirm.SetValue("Admin123!")
	m, _ = m.submitBootstrap()
	if m.mode != viewSetup {
		t.Fatalf("expected viewSetup after creating first admin, got %v (err=%q)", m.mode, m.bootstrap.errMsg)
	}

	// 2. Register server -> automatically opens service picker (viewPicker).
	m.setup.name.SetValue("Protheus-01")
	m.setup.host.SetValue("192.168.0.10")
	m.setup.port.SetValue("5985")
	m.setup.user.SetValue(`EMPRESA\svc_sentinel`)
	m.setup.pass.SetValue("SuperSecret123!")

	m, cmd := m.submitSetup()
	if m.mode != viewPicker {
		t.Fatalf("expected viewPicker after saving first server, got %v (err=%q)", m.mode, m.setup.errMsg)
	}

	// 3. Load services in picker, select only "AppServer", save with Ctrl+S.
	next, _ := m.Update(cmd())
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	m = next.(Model)
	next, dashCmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(Model)
	if m.mode != viewMain {
		t.Fatalf("expected viewMain after saving picker selection, got %v", m.mode)
	}

	// 4. Unified dashboard shows ONLY AppServer.
	next, _ = m.Update(dashCmd())
	m = next.(Model)
	if len(m.filtered) != 1 || m.filtered[0].Service.Name != "AppServer" {
		t.Fatalf("expected only AppServer on dashboard, got %+v", m.filtered)
	}
	if strings.Contains(m.View(), "wuauserv") {
		t.Fatalf("unselected service wuauserv must not appear on main dashboard")
	}

	// 5. Admin can stop AppServer (opens confirm modal -> Enter executes).
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = next.(Model)
	if m.modal != modalConfirmAction {
		t.Fatalf("expected confirmation modal for admin stop, got %v", m.modal)
	}
	next, actCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	actCmd()
	if len(mock.actions) != 1 || mock.actions[0] != "stop:AppServer" {
		t.Fatalf("unexpected actions: %v", mock.actions)
	}

	// 6. RBAC test: create a restricted user (only service.view + service.start) and sign in.
	gid, err := st.SaveGroup(0, "StartOnly", "Only start", []string{auth.PermServiceView, auth.PermServiceStart})
	if err != nil {
		t.Fatalf("SaveGroup: %v", err)
	}
	if _, err := st.CreateUser("joao", "Joao123!", false, []int64{gid}); err != nil {
		t.Fatalf("CreateUser joao: %v", err)
	}

	m2 := New(st, mock, nil, "ssh-joao")
	defer m2.Close()
	if m2.mode != viewLogin {
		t.Fatalf("expected viewLogin when users already exist, got %v", m2.mode)
	}
	m2.login.user.SetValue("joao")
	m2.login.pass.SetValue("Joao123!")
	m2, dCmd := m2.submitLogin()
	if m2.mode != viewMain {
		t.Fatalf("expected viewMain after login, got %v", m2.mode)
	}
	next, _ = m2.Update(dCmd())
	m2 = next.(Model)

	// Restricted user CANNOT stop ('x') or open admin ('u') or add server ('a').
	next, _ = m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m2 = next.(Model)
	if m2.modal == modalConfirmAction || !m2.statusIsErr {
		t.Fatalf("expected stop to be denied for StartOnly group")
	}
	next, _ = m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m2 = next.(Model)
	if m2.mode == viewAdmin {
		t.Fatal("restricted user must not open admin view")
	}
	next, _ = m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m2 = next.(Model)
	if m2.mode == viewSetup {
		t.Fatal("restricted user must not open server setup view")
	}

	// Restricted user CAN start ('s').
	next, startCmd := m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	m2 = next.(Model)
	if startCmd == nil {
		t.Fatal("expected start command for user with service.start permission")
	}
	startCmd()
	if len(mock.actions) != 2 || mock.actions[1] != "start:AppServer" {
		t.Fatalf("expected start:AppServer to succeed, got %v", mock.actions)
	}
}
