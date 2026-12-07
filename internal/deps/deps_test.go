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

func TestBlockRulesAndOrEvaluation(t *testing.T) {
	tmp := t.TempDir()
	key, _ := crypto.LoadOrCreateKey("", filepath.Join(tmp, "master.key"))
	box, _ := crypto.NewBox(key)
	st, err := store.Open(filepath.Join(tmp, "sentinel.db"), box)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer st.Close()

	srv1ID, _ := st.SaveServer(store.Server{Name: "SRV-PRI", Host: "10.0.1.1", Port: 5985, Username: `DOM\svc`, Password: "pwd"})
	srv2ID, _ := st.SaveServer(store.Server{Name: "SRV-DR", Host: "10.0.1.2", Port: 5985, Username: `DOM\svc`, Password: "pwd"})

	_ = st.SetMonitored(srv1ID, []store.MonitoredService{
		{ServerID: srv1ID, ServiceName: "AppServer"},
		{ServerID: srv1ID, ServiceName: "DBPrimary"},
		{ServerID: srv1ID, ServiceName: "Maintenance"},
	})
	_ = st.SetMonitored(srv2ID, []store.MonitoredService{
		{ServerID: srv2ID, ServiceName: "DBStandby"},
	})

	appID, _ := st.FindMonitoredID(srv1ID, "AppServer")
	dbPriID, _ := st.FindMonitoredID(srv1ID, "DBPrimary")
	maintID, _ := st.FindMonitoredID(srv1ID, "Maintenance")
	dbDRID, _ := st.FindMonitoredID(srv2ID, "DBStandby")

	// Expression:
	// IF (DBPrimary IS RUNNING AND Maintenance IS STOPPED)
	// OR (DBStandby IS RUNNING)
	// -> ALLOW START AppServer
	blocks := []store.RuleBlock{
		{
			Conditions: []store.RuleCondition{
				{TargetMonitoredID: dbPriID, Condition: store.CondRunning},
				{TargetMonitoredID: maintID, Condition: store.CondStopped},
			},
		},
		{
			Conditions: []store.RuleCondition{
				{TargetMonitoredID: dbDRID, Condition: store.CondRunning},
			},
		},
	}
	if err := st.SaveRuleBlocks(appID, string(winrm.ActionStart), blocks); err != nil {
		t.Fatalf("SaveRuleBlocks: %v", err)
	}

	srv1, _ := st.GetServerByID(srv1ID)
	client := &stubWinRM{
		statuses: map[string]string{
			"10.0.1.1:dbprimary":   "Running",
			"10.0.1.1:maintenance": "Running", // breaks Block 1
			"10.0.1.2:dbstandby":   "Stopped", // breaks Block 2
		},
	}

	// Both blocks fail -> blocked.
	if err := CheckAction(context.Background(), st, client, srv1, "AppServer", winrm.ActionStart); err == nil {
		t.Fatal("expected start to be blocked when both OR blocks fail")
	}

	// Block 2 passes (DBStandby Running) even though Block 1 still fails -> allowed!
	client.statuses["10.0.1.2:dbstandby"] = "Running"
	if err := CheckAction(context.Background(), st, client, srv1, "AppServer", winrm.ActionStart); err != nil {
		t.Fatalf("expected start to be allowed when OR block 2 passes, got: %v", err)
	}

	// Block 2 fails, Block 1 passes (DBPrimary Running AND Maintenance Stopped) -> allowed!
	client.statuses["10.0.1.2:dbstandby"] = "Stopped"
	client.statuses["10.0.1.1:maintenance"] = "Stopped"
	if err := CheckAction(context.Background(), st, client, srv1, "AppServer", winrm.ActionStart); err != nil {
		t.Fatalf("expected start to be allowed when block 1 passes, got: %v", err)
	}
}
