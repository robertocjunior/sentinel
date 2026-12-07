// Package winrm queries and controls Windows Services remotely over WinRM
// (HTTP 5985 / HTTPS 5986) using NTLM authentication.
package winrm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	winrmlib "github.com/masterzen/winrm"
	"github.com/robertocjunior/sentinel/internal/store"
)

// Action represents an allowed Windows Service control operation.
type Action string

const (
	ActionStart   Action = "start"
	ActionStop    Action = "stop"
	ActionRestart Action = "restart"
)

// Service describes a Windows Service returned by Get-Service.
type Service struct {
	Name        string
	DisplayName string
	Status      string // Running, Stopped, StartPending, StopPending, Paused, etc.
	StartType   string // Automatic, Manual, Disabled
}

// Client is the interface used by the UI so tests can mock WinRM cleanly.
type Client interface {
	ListServices(ctx context.Context, srv store.Server) ([]Service, error)
	ListSpecificServices(ctx context.Context, srv store.Server, names []string) ([]Service, error)
	ControlService(ctx context.Context, srv store.Server, serviceName string, action Action) error
}

// RealClient talks to live Windows Servers over WinRM.
type RealClient struct {
	Timeout time.Duration
}

// NewClient returns a RealClient with a sensible default timeout.
func NewClient() *RealClient {
	return &RealClient{Timeout: 25 * time.Second}
}

// validServiceName strictly restricts Windows service names to safe characters,
// preventing PowerShell injection even before quoting.
var validServiceName = regexp.MustCompile(`^[A-Za-z0-9._\-$ ]{1,256}$`)

// ValidateServiceName returns an error if name contains characters not allowed
// in a Windows Service name.
func ValidateServiceName(name string) error {
	if !validServiceName.MatchString(name) {
		return fmt.Errorf("invalid service name: %q", name)
	}
	return nil
}

// BuildControlScript generates a hardened PowerShell command for start/stop/restart.
func BuildControlScript(serviceName string, action Action) (string, error) {
	if err := ValidateServiceName(serviceName); err != nil {
		return "", err
	}
	quoted := "'" + strings.ReplaceAll(serviceName, "'", "''") + "'"
	switch action {
	case ActionStart:
		return fmt.Sprintf("Start-Service -Name %s -ErrorAction Stop", quoted), nil
	case ActionStop:
		return fmt.Sprintf("Stop-Service -Name %s -Force -ErrorAction Stop", quoted), nil
	case ActionRestart:
		return fmt.Sprintf("Restart-Service -Name %s -Force -ErrorAction Stop", quoted), nil
	default:
		return "", fmt.Errorf("unsupported action: %q", action)
	}
}

// BuildListSpecificScript generates a hardened PowerShell command to query only
// the requested Windows service names.
func BuildListSpecificScript(names []string) (string, error) {
	if len(names) == 0 {
		return "", errors.New("no service names provided")
	}
	quoted := make([]string, 0, len(names))
	for _, n := range names {
		if err := ValidateServiceName(n); err != nil {
			return "", err
		}
		quoted = append(quoted, "'"+strings.ReplaceAll(n, "'", "''")+"'")
	}
	return fmt.Sprintf(
		`Get-Service -Name @(%s) -ErrorAction SilentlyContinue | Select-Object Name,DisplayName,@{N='Status';E={$_.Status.ToString()}},@{N='StartType';E={$_.StartType.ToString()}} | ConvertTo-Json -Compress`,
		strings.Join(quoted, ","),
	), nil
}

// ListSpecificServices queries only the specified service names on a Windows Server.
func (c *RealClient) ListSpecificServices(ctx context.Context, srv store.Server, names []string) ([]Service, error) {
	if len(names) == 0 {
		return nil, nil
	}
	script, err := BuildListSpecificScript(names)
	if err != nil {
		return nil, err
	}
	stdout, stderr, exitCode, err := c.runPowerShell(ctx, srv, script)
	if err != nil {
		return nil, err
	}
	if exitCode != 0 {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = fmt.Sprintf("PowerShell exited with code %d", exitCode)
		}
		return nil, errors.New(msg)
	}
	return ParseServicesJSON(stdout)
}

// ListServices fetches all services from a Windows Server via WinRM.
func (c *RealClient) ListServices(ctx context.Context, srv store.Server) ([]Service, error) {
	script := `Get-Service | Select-Object Name,DisplayName,@{N='Status';E={$_.Status.ToString()}},@{N='StartType';E={$_.StartType.ToString()}} | ConvertTo-Json -Compress`
	stdout, stderr, exitCode, err := c.runPowerShell(ctx, srv, script)
	if err != nil {
		return nil, err
	}
	if exitCode != 0 {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = fmt.Sprintf("PowerShell exited with code %d", exitCode)
		}
		return nil, errors.New(msg)
	}
	return ParseServicesJSON(stdout)
}

// ControlService runs Start-Service, Stop-Service or Restart-Service on the target server.
func (c *RealClient) ControlService(ctx context.Context, srv store.Server, serviceName string, action Action) error {
	script, err := BuildControlScript(serviceName, action)
	if err != nil {
		return err
	}
	_, stderr, exitCode, err := c.runPowerShell(ctx, srv, script)
	if err != nil {
		return err
	}
	if exitCode != 0 {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = fmt.Sprintf("PowerShell exited with code %d", exitCode)
		}
		return errors.New(msg)
	}
	return nil
}

func (c *RealClient) runPowerShell(ctx context.Context, srv store.Server, script string) (string, string, int, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	endpoint := winrmlib.NewEndpoint(srv.Host, srv.Port, srv.UseHTTPS, srv.InsecureTLS, nil, nil, nil, timeout)
	params := winrmlib.DefaultParameters
	params.TransportDecorator = func() winrmlib.Transporter {
		return &winrmlib.ClientNTLM{}
	}

	client, err := winrmlib.NewClientWithParameters(endpoint, srv.Username, srv.Password, params)
	if err != nil {
		return "", "", -1, fmt.Errorf("winrm client init: %w", err)
	}

	cmd := winrmlib.Powershell(script)
	var stdout, stderr bytes.Buffer
	exitCode, err := client.RunWithContext(ctx, cmd, &stdout, &stderr)
	if err != nil {
		return stdout.String(), stderr.String(), exitCode, fmt.Errorf("winrm exec (%s:%d): %w", srv.Host, srv.Port, err)
	}
	return stdout.String(), stderr.String(), exitCode, nil
}

type rawService struct {
	Name        string      `json:"Name"`
	DisplayName string      `json:"DisplayName"`
	Status      interface{} `json:"Status"`
	StartType   interface{} `json:"StartType"`
}

// ParseServicesJSON parses PowerShell's ConvertTo-Json output (handles both a
// single JSON object and an array of objects).
func ParseServicesJSON(raw string) ([]Service, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var list []rawService
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, fmt.Errorf("parse services json: %w", err)
		}
	} else {
		var single rawService
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil, fmt.Errorf("parse service json: %w", err)
		}
		list = []rawService{single}
	}

	out := make([]Service, 0, len(list))
	for _, r := range list {
		out = append(out, Service{
			Name:        r.Name,
			DisplayName: r.DisplayName,
			Status:      normalizeStatus(r.Status),
			StartType:   normalizeStartType(r.StartType),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func normalizeStatus(v interface{}) string {
	switch x := v.(type) {
	case string:
		if x != "" {
			return x
		}
	case float64:
		switch int(x) {
		case 1:
			return "Stopped"
		case 2:
			return "StartPending"
		case 3:
			return "StopPending"
		case 4:
			return "Running"
		case 5:
			return "ContinuePending"
		case 6:
			return "PausePending"
		case 7:
			return "Paused"
		default:
			return strconv.Itoa(int(x))
		}
	}
	return "Unknown"
}

func normalizeStartType(v interface{}) string {
	switch x := v.(type) {
	case string:
		if x != "" {
			return x
		}
	case float64:
		switch int(x) {
		case 2:
			return "Automatic"
		case 3:
			return "Manual"
		case 4:
			return "Disabled"
		default:
			return strconv.Itoa(int(x))
		}
	}
	return "-"
}
