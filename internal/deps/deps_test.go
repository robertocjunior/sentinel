package deps

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robertocjunior/sentinel/internal/crypto"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

type stubWinRM struct {
	// key: "host:servicename" (lowercase) -> status
	statuses map[string]string
}

func (s *stubWinRM) ListServices(_ context.Context, _ store.Server) ([]winrm.Service, error) {
	return nil, nil
}

func (s *stubWinRM) ListSpecificServices(_ context.Context, srv store.Server, names []string) ([]winrm.Service, error) {
	var out []winrm.Service
	for _, n := range names {
		k := strings.ToLower(srv.Host + ":" + n)
		if st, ok := s.statuses[k]; ok {
			out = append(out, winrm.Service{Name: n, Status: st})
		}
	}
	return out, nil
}

func (s *stubWinRM) ControlService(_ context.Context, _ store.Server, _ string, _ winrm.Action) error {
	return nil
}

func TestHasCycleDetection(t *testing.T) {
	existing := []store.DependencyRecord{
		{SourceMonitoredID: 1, TargetMonitoredID: 2, RuleType: store.RuleRequiresRunning},
		{SourceMonitoredID: 2, TargetMonitoredID: 3, RuleType: store.RuleRequiresRunning},
	}

	if !HasCycle(existing, 3, 1, store.RuleRequiresRunning) {
		t.Fatal("expected cycle 1->2->3->1 to be detected")
	}
	if !HasCycle(existing, 2, 1, store.RuleRequiresRunning) {
		t.Fatal("expected cycle 1->2->1 to be detected")
	}
	if !HasCycle(existing, 1, 1, store.RuleRequiresRunning) {
		t.Fatal("expected self-cycle to be detected")
	}
	if HasCycle(existing, 4, 1, store.RuleRequiresRunning) {
		t.Fatal("did not expect 4->1 to form a cycle")
	}
}

func TestTopoOrderForStart(t *testing.T) {
	// App (1) requires Broker (2), Broker (2) requires DB (3).
	rules := []store.DependencyRecord{
		{SourceMonitoredID: 1, TargetMonitoredID: 2, RuleType: store.RuleRequiresRunning},
		{SourceMonitoredID: 2, TargetMonitoredID: 3, RuleType: store.RuleRequiresRunning},
	}
	order, err := TopoOrderForStart([]int64{1, 2, 3}, rules)
	if err != nil {
		t.Fatalf("TopoOrderForStart: %v", err)
	}
	// Expected: DB (3) -> Broker (2) -> App (1)
	if len(order) != 3 || order[0] != 3 || order[1] != 2 || order[2] != 1 {
		t.Fatalf("got order %v, want [3 2 1]", order)
	}
}

func TestCrossServerDependencyEnforcement(t *testing.T) {
	tmp := t.TempDir()
	key, _ := crypto.LoadOrCreateKey("", filepath.Join(tmp, "master.key"))
	box, _ := crypto.NewBox(key)
	st, err := store.Open(filepath.Join(tmp, "sentinel.db"), box)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer st.Close()

	srvDBID, _ := st.SaveServer(store.Server{Name: "DB-SRV", Host: "10.0.0.1", Port: 5985, Username: `DOM\svc`, Password: "pwd"})
	srvAppID, _ := st.SaveServer(store.Server{Name: "APP-SRV", Host: "10.0.0.2", Port: 5985, Username: `DOM\svc`, Password: "pwd"})

	_ = st.SetMonitored(srvDBID, []store.MonitoredService{
		{ServerID: srvDBID, ServiceName: "MSSQLSERVER", DisplayName: "SQL Server"},
		{ServerID: srvDBID, ServiceName: "BackupJob", DisplayName: "Backup"},
	})
	_ = st.SetMonitored(srvAppID, []store.MonitoredService{
		{ServerID: srvAppID, ServiceName: "AppServer", DisplayName: "TOTVS AppServer"},
	})

	dbMonID, _ := st.FindMonitoredID(srvDBID, "MSSQLSERVER")
	bkpMonID, _ := st.FindMonitoredID(srvDBID, "BackupJob")
	appMonID, _ := st.FindMonitoredID(srvAppID, "AppServer")

	// Rules:
	// 1. AppServer (APP-SRV) only starts if MSSQLSERVER (DB-SRV) is Running.
	// 2. AppServer (APP-SRV) only starts if BackupJob (DB-SRV) is Stopped.
	// 3. MSSQLSERVER (DB-SRV) cannot stop while AppServer (APP-SRV) is Running.
	_, _ = st.AddDependency(appMonID, dbMonID, store.RuleRequiresRunning)
	_, _ = st.AddDependency(appMonID, bkpMonID, store.RuleRequiresStopped)
	_, _ = st.AddDependency(appMonID, dbMonID, store.RuleBlockStopIfRunning)

	srvDB, _ := st.GetServerByID(srvDBID)
	srvApp, _ := st.GetServerByID(srvAppID)

	client := &stubWinRM{
		statuses: map[string]string{
			"10.0.0.1:mssqlserver": "Stopped",
			"10.0.0.1:backupjob":   "Stopped",
			"10.0.0.2:appserver":   "Stopped",
		},
	}

	// Starting AppServer must fail because MSSQLSERVER is Stopped.
	if err := CheckAction(context.Background(), st, client, srvApp, "AppServer", winrm.ActionStart); err == nil {
		t.Fatal("expected AppServer start to be blocked while MSSQLSERVER is Stopped")
	}

	// Start MSSQLSERVER, but set BackupJob Running -> AppServer must still be blocked.
	client.statuses["10.0.0.1:mssqlserver"] = "Running"
	client.statuses["10.0.0.1:backupjob"] = "Running"
	if err := CheckAction(context.Background(), st, client, srvApp, "AppServer", winrm.ActionStart); err == nil {
		t.Fatal("expected AppServer start to be blocked while BackupJob is Running")
	}

	// Stop BackupJob -> AppServer start is now allowed!
	client.statuses["10.0.0.1:backupjob"] = "Stopped"
	if err := CheckAction(context.Background(), st, client, srvApp, "AppServer", winrm.ActionStart); err != nil {
		t.Fatalf("expected AppServer start to be allowed, got: %v", err)
	}

	// With AppServer Running, stopping MSSQLSERVER must be blocked.
	client.statuses["10.0.0.2:appserver"] = "Running"
	if err := CheckAction(context.Background(), st, client, srvDB, "MSSQLSERVER", winrm.ActionStop); err == nil {
		t.Fatal("expected MSSQLSERVER stop to be blocked while AppServer is Running")
	}

	// Stop AppServer -> stopping MSSQLSERVER is now allowed.
	client.statuses["10.0.0.2:appserver"] = "Stopped"
	if err := CheckAction(context.Background(), st, client, srvDB, "MSSQLSERVER", winrm.ActionStop); err != nil {
		t.Fatalf("expected MSSQLSERVER stop to be allowed, got: %v", err)
	}
}
