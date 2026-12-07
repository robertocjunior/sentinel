// Package deps validates service dependencies (including cross-server rules),
// prevents dependency cycles, and computes topological execution order.
package deps

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

// HasCycle reports whether adding (newSourceID -> newTargetID) would create a
// cycle in the requires_running dependency graph.
func HasCycle(existing []store.DependencyRecord, newSourceID, newTargetID int64, ruleType string) bool {
	if newSourceID == newTargetID {
		return true
	}
	if ruleType != store.RuleRequiresRunning {
		return false
	}

	adj := map[int64][]int64{}
	for _, d := range existing {
		if d.RuleType == store.RuleRequiresRunning {
			adj[d.SourceMonitoredID] = append(adj[d.SourceMonitoredID], d.TargetMonitoredID)
		}
	}
	adj[newSourceID] = append(adj[newSourceID], newTargetID)

	// Check if newSourceID is reachable starting from newTargetID.
	visited := map[int64]bool{}
	stack := []int64{newTargetID}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == newSourceID {
			return true
		}
		if visited[cur] {
			continue
		}
		visited[cur] = true
		stack = append(stack, adj[cur]...)
	}
	return false
}

// CheckAction evaluates all dependency rules applicable to (srv, serviceName, action)
// by querying live service states via WinRM (supporting cross-server rules).
// Returns nil if the action is allowed, or a descriptive error explaining which
// dependency blocked the operation.
func CheckAction(
	ctx context.Context,
	st *store.Store,
	client winrm.Client,
	srv store.Server,
	serviceName string,
	action winrm.Action,
) error {
	if st == nil || client == nil {
		return nil
	}
	monID, err := st.FindMonitoredID(srv.ID, serviceName)
	if err != nil {
		return nil // not tracked as monitored
	}

	// 1. Evaluate visual block rules (SE / E / OU) configured for this service + action.
	if err := CheckRuleBlocks(ctx, st, client, monID, serviceName, action); err != nil {
		return err
	}

	allDeps, err := st.ListDependencies()
	if err != nil || len(allDeps) == 0 {
		return nil
	}

	// Cache live status lookups per (serverID, serviceName) within this check.
	statusCache := map[string]string{}
	queryStatus := func(serverID int64, svcName string) (string, error) {
		key := fmt.Sprintf("%d:%s", serverID, strings.ToLower(svcName))
		if v, ok := statusCache[key]; ok {
			return v, nil
		}
		targetSrv, err := st.GetServerByID(serverID)
		if err != nil {
			return "", err
		}
		svcs, err := client.ListSpecificServices(ctx, targetSrv, []string{svcName})
		if err != nil {
			return "", err
		}
		stVal := "NotFound"
		for _, s := range svcs {
			if strings.EqualFold(s.Name, svcName) {
				stVal = s.Status
				break
			}
		}
		statusCache[key] = stVal
		return stVal, nil
	}

	for _, d := range allDeps {
		// Rules where THIS service is the source (checked on Start and Restart).
		if d.SourceMonitoredID == monID && (action == winrm.ActionStart || action == winrm.ActionRestart) {
			switch d.RuleType {
			case store.RuleRequiresRunning:
				actual, err := queryStatus(d.TargetServerID, d.TargetServiceName)
				if err != nil {
					return fmt.Errorf("dependencia (%s/%s): falha ao consultar estado: %w", d.TargetServerLabel, d.TargetServiceName, err)
				}
				if !strings.EqualFold(actual, "Running") {
					return fmt.Errorf("bloqueado: %s exige %s/%s em Running (atual: %s)", serviceName, d.TargetServerLabel, d.TargetServiceName, actual)
				}
			case store.RuleRequiresStopped:
				actual, err := queryStatus(d.TargetServerID, d.TargetServiceName)
				if err != nil {
					return fmt.Errorf("dependencia (%s/%s): falha ao consultar estado: %w", d.TargetServerLabel, d.TargetServiceName, err)
				}
				if !strings.EqualFold(actual, "Stopped") {
					return fmt.Errorf("bloqueado: %s exige %s/%s em Stopped (atual: %s)", serviceName, d.TargetServerLabel, d.TargetServiceName, actual)
				}
			}
		}

		// Rules where THIS service is the target (checked on Stop and Restart).
		if d.TargetMonitoredID == monID && (action == winrm.ActionStop || action == winrm.ActionRestart) {
			if d.RuleType == store.RuleBlockStopIfRunning {
				actual, err := queryStatus(d.SourceServerID, d.SourceServiceName)
				if err != nil {
					return fmt.Errorf("dependencia (%s/%s): falha ao consultar estado: %w", d.SourceServerLabel, d.SourceServiceName, err)
				}
				if strings.EqualFold(actual, "Running") {
					return fmt.Errorf("bloqueado: %s/%s esta Running e impede parar %s", d.SourceServerLabel, d.SourceServiceName, serviceName)
				}
			}
		}
	}

	return nil
}

// TopoOrderForStart orders monitoredIDs so that prerequisites (targets of
// requires_running) come before dependents (sources).
func TopoOrderForStart(monitoredIDs []int64, allDeps []store.DependencyRecord) ([]int64, error) {
	inSet := make(map[int64]bool, len(monitoredIDs))
	for _, id := range monitoredIDs {
		inSet[id] = true
	}

	inDegree := make(map[int64]int, len(monitoredIDs))
	dependents := make(map[int64][]int64, len(monitoredIDs))
	for _, id := range monitoredIDs {
		inDegree[id] = 0
	}

	for _, d := range allDeps {
		if d.RuleType != store.RuleRequiresRunning {
			continue
		}
		if inSet[d.SourceMonitoredID] && inSet[d.TargetMonitoredID] {
			// Target must start before Source.
			dependents[d.TargetMonitoredID] = append(dependents[d.TargetMonitoredID], d.SourceMonitoredID)
			inDegree[d.SourceMonitoredID]++
		}
	}

	var queue []int64
	for _, id := range monitoredIDs {
		if inDegree[id] == 0 {
			queue = append(queue, id)
		}
	}

	order := make([]int64, 0, len(monitoredIDs))
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		order = append(order, cur)
		for _, dep := range dependents[cur] {
			inDegree[dep]--
			if inDegree[dep] == 0 {
				queue = append(queue, dep)
			}
		}
	}

	if len(order) != len(monitoredIDs) {
		return nil, errors.New("dependency cycle detected")
	}
	return order, nil
}
