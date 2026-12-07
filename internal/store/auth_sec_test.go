package store

import (
	"path/filepath"
	"testing"

	"github.com/robertocjunior/sentinel/internal/auth"
	"github.com/robertocjunior/sentinel/internal/crypto"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	tmp := t.TempDir()
	key, err := crypto.LoadOrCreateKey("", filepath.Join(tmp, "master.key"))
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	box, _ := crypto.NewBox(key)
	st, err := Open(filepath.Join(tmp, "sentinel.db"), box)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestAuthRBACAndLastAdminProtection(t *testing.T) {
	st := openTestStore(t)

	adminID, err := st.CreateUser("rootadmin", "Admin@123", true, nil)
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}

	// Cannot delete or deactivate the last active admin.
	if err := st.DeleteUser(adminID); err == nil {
		t.Fatal("expected error deleting last active admin")
	}
	if err := st.UpdateUser(adminID, "rootadmin", "", false, true, nil); err == nil {
		t.Fatal("expected error demoting last active admin")
	}
	if err := st.UpdateUser(adminID, "rootadmin", "", true, false, nil); err == nil {
		t.Fatal("expected error deactivating last active admin")
	}

	// Create custom group with only service.view + service.start.
	gid, err := st.SaveGroup(0, "StartOnly", "Can only start", []string{
		auth.PermServiceView,
		auth.PermServiceStart,
	})
	if err != nil {
		t.Fatalf("SaveGroup: %v", err)
	}

	opID, err := st.CreateUser("operador1", "Senha@123", false, []int64{gid})
	if err != nil {
		t.Fatalf("CreateUser operator: %v", err)
	}

	// Wrong password rejected.
	if _, err := st.Authenticate("operador1", "wrongpass"); err == nil {
		t.Fatal("expected wrong password to fail")
	}

	// Valid login resolves group permissions accurately.
	p, err := st.Authenticate("operador1", "Senha@123")
	if err != nil {
		t.Fatalf("Authenticate operator: %v", err)
	}
	if p.IsAdmin {
		t.Fatal("operator must not be admin")
	}
	if !p.Can(auth.PermServiceStart) || !p.Can(auth.PermServiceView) {
		t.Fatal("operator should have service.view and service.start")
	}
	if p.Can(auth.PermServiceStop) || p.Can(auth.PermAdminUsers) || p.Can(auth.PermConfigServers) {
		t.Fatal("operator must not have stop, admin.users, or config.servers")
	}

	// Disabled user cannot authenticate.
	if err := st.UpdateUser(opID, "operador1", "", false, false, []int64{gid}); err != nil {
		t.Fatalf("disable operator: %v", err)
	}
	if _, err := st.Authenticate("operador1", "Senha@123"); err == nil {
		t.Fatal("disabled user must not authenticate")
	}
}
