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

func (m *mockWinRM) ControlService(_ context.Context, _ store.Server, name string, action winrm.Action) error {
	m.actions = append(m.actions, string(action)+":"+name)
	return nil
}

func TestFirstRunOpensSetupAndSavesEncryptedServer(t *testing.T) {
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
			{Name: "Spooler", DisplayName: "Print Spooler", Status: "Running", StartType: "Automatic"},
		},
	}

	m := New(st, mock, nil, "tester")
	defer m.Close()

	if m.mode != viewSetup {
		t.Fatalf("expected first run to open viewSetup, got %v", m.mode)
	}

	// Fill setup form and submit.
	m.setup.host.SetValue("192.168.0.10")
	m.setup.port.SetValue("5985")
	m.setup.user.SetValue(`EMPRESA\svc_sentinel`)
	m.setup.pass.SetValue("SuperSecret123!")

	m, cmd := m.submitSetup()
	if m.mode != viewMain {
		t.Fatalf("expected viewMain after submitSetup, got %v (err=%q)", m.mode, m.setup.errMsg)
	}
	if cmd == nil {
		t.Fatal("expected refresh command after saving server")
	}

	// Execute async refresh message.
	msg := cmd()
	next, _ := m.Update(msg)
	m = next.(Model)
	if len(m.filtered) != 1 || m.filtered[0].Name != "Spooler" {
		t.Fatalf("expected Spooler service loaded, got %+v", m.filtered)
	}

	// Render view to verify no panic and expected content.
	v := m.View()
	if !strings.Contains(v, "Spooler") {
		t.Fatalf("expected rendered view to contain Spooler")
	}

	// Trigger stop -> should open confirmation modal.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = next.(Model)
	if m.modal != modalConfirmAction {
		t.Fatalf("expected confirmation modal for stop, got %v", m.modal)
	}

	// Confirm with Enter -> runs mock action.
	next, actCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if actCmd == nil {
		t.Fatal("expected action command on confirm")
	}
	actCmd()
	if len(mock.actions) != 1 || mock.actions[0] != "stop:Spooler" {
		t.Fatalf("unexpected actions: %v", mock.actions)
	}
}
