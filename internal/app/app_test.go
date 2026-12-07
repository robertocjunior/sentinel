package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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

func TestSetupToPickerToUnifiedDashboardFlow(t *testing.T) {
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

	if m.mode != viewSetup {
		t.Fatalf("expected first run to open viewSetup, got %v", m.mode)
	}

	// 1. Register server -> automatically opens service picker (viewPicker).
	m.setup.name.SetValue("Protheus-01")
	m.setup.host.SetValue("192.168.0.10")
	m.setup.port.SetValue("5985")
	m.setup.user.SetValue(`EMPRESA\svc_sentinel`)
	m.setup.pass.SetValue("SuperSecret123!")

	m, cmd := m.submitSetup()
	if m.mode != viewPicker {
		t.Fatalf("expected viewPicker after saving first server, got %v (err=%q)", m.mode, m.setup.errMsg)
	}
	if cmd == nil {
		t.Fatal("expected picker load command")
	}

	// 2. Receive full service list in picker.
	next, _ := m.Update(cmd())
	m = next.(Model)
	if len(m.picker.filtered) != 3 {
		t.Fatalf("expected 3 services in picker, got %d", len(m.picker.filtered))
	}

	// 3. Select only "AppServer" (index 0) using Space, then save with Ctrl+S.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	m = next.(Model)
	if len(m.picker.selected) != 1 {
		t.Fatalf("expected 1 selected service, got %d", len(m.picker.selected))
	}

	next, dashCmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(Model)
	if m.mode != viewMain {
		t.Fatalf("expected viewMain after saving picker selection, got %v", m.mode)
	}
	if dashCmd == nil {
		t.Fatal("expected dashboard refresh command")
	}

	// 4. Unified dashboard shows ONLY the selected service (AppServer), not Spooler or wuauserv.
	next, _ = m.Update(dashCmd())
	m = next.(Model)
	if len(m.filtered) != 1 || m.filtered[0].Service.Name != "AppServer" {
		t.Fatalf("expected only AppServer on dashboard, got %+v", m.filtered)
	}

	v := m.View()
	if !strings.Contains(v, "AppServer") || !strings.Contains(v, "Protheus-01") {
		t.Fatalf("expected rendered dashboard to contain AppServer and Protheus-01")
	}
	if strings.Contains(v, "wuauserv") {
		t.Fatalf("unselected service wuauserv must not appear on main dashboard")
	}

	// 5. Stop AppServer -> opens confirmation modal -> Enter executes stop.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = next.(Model)
	if m.modal != modalConfirmAction {
		t.Fatalf("expected confirmation modal for stop, got %v", m.modal)
	}
	next, actCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if actCmd == nil {
		t.Fatal("expected action command on confirm")
	}
	actCmd()
	if len(mock.actions) != 1 || mock.actions[0] != "stop:AppServer" {
		t.Fatalf("unexpected actions: %v", mock.actions)
	}
}
