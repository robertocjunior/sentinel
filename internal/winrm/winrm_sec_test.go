package winrm

import "testing"

func TestValidateServiceNameBlocksInjection(t *testing.T) {
	bad := []string{
		"",
		"Spooler; calc.exe",
		"Spooler' -Force; whoami #",
		"$(whoami)",
		"Spooler | Out-File C:\\x",
		"Spooler\nRestart-Computer",
		"Spooler`nwhoami",
	}
	for _, name := range bad {
		if err := ValidateServiceName(name); err == nil {
			t.Errorf("expected invalid service name %q to be rejected", name)
		}
		if _, err := BuildControlScript(name, ActionRestart); err == nil {
			t.Errorf("expected BuildControlScript(%q) to fail", name)
		}
	}

	good := []string{
		"Spooler",
		"MSSQL$SQLEXPRESS",
		"TOTVS-AppServer_01",
		"wuauserv",
		"My Service.1",
	}
	for _, name := range good {
		if err := ValidateServiceName(name); err != nil {
			t.Errorf("expected valid service name %q, got error: %v", name, err)
		}
		if _, err := BuildControlScript(name, ActionStart); err != nil {
			t.Errorf("BuildControlScript(%q) unexpected error: %v", name, err)
		}
	}

	if _, err := BuildListSpecificScript([]string{"Spooler", "Spooler; whoami"}); err == nil {
		t.Error("expected BuildListSpecificScript to reject injected service name")
	}
	script, err := BuildListSpecificScript([]string{"Spooler", "TOTVS-AppServer_01"})
	if err != nil {
		t.Fatalf("BuildListSpecificScript valid failed: %v", err)
	}
	if script == "" {
		t.Fatal("expected non-empty PowerShell script")
	}
}

func TestParseServicesJSONSingleAndArray(t *testing.T) {
	single := `{"Name":"Spooler","DisplayName":"Print Spooler","Status":4,"StartType":2}`
	svcs, err := ParseServicesJSON(single)
	if err != nil {
		t.Fatalf("single parse failed: %v", err)
	}
	if len(svcs) != 1 || svcs[0].Name != "Spooler" || svcs[0].Status != "Running" || svcs[0].StartType != "Automatic" {
		t.Fatalf("unexpected single result: %+v", svcs)
	}

	arr := `[{"Name":"wuauserv","DisplayName":"Windows Update","Status":"Stopped","StartType":"Manual"},{"Name":"AppServer","DisplayName":"TOTVS AppServer","Status":"Running","StartType":"Automatic"}]`
	svcs, err = ParseServicesJSON(arr)
	if err != nil {
		t.Fatalf("array parse failed: %v", err)
	}
	if len(svcs) != 2 || svcs[0].Name != "AppServer" || svcs[1].Name != "wuauserv" {
		t.Fatalf("unexpected array result (should be sorted): %+v", svcs)
	}
}
