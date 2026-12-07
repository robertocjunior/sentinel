package deps

import (
	"context"
	"fmt"
	"strings"

	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

// EvaluateCondition checks whether actualStatus satisfies a RuleCondition operator.
func EvaluateCondition(condition, actualStatus string) bool {
	switch condition {
	case store.CondRunning:
		return strings.EqualFold(actualStatus, "Running")
	case store.CondStopped:
		return strings.EqualFold(actualStatus, "Stopped")
	case store.CondNotRunning:
		return !strings.EqualFold(actualStatus, "Running")
	default:
		return false
	}
}

// CheckRuleBlocks evaluates the visual block rules (OR of AND blocks) configured
// for (monID, action). Returns nil if no blocks are configured or if at least
// one block has all its conditions satisfied.
func CheckRuleBlocks(
	ctx context.Context,
	st *store.Store,
	client winrm.Client,
	monID int64,
	serviceName string,
	action winrm.Action,
) error {
	blocks, err := st.GetRuleBlocks(monID, string(action))
	if err != nil || len(blocks) == 0 {
		return nil
	}

	infoMap, err := st.GetMonitoredInfoMap()
	if err != nil {
		return err
	}

	statusCache := map[int64]string{}
	queryTarget := func(targetMonID int64) (store.MonitoredTargetInfo, string, error) {
		info, ok := infoMap[targetMonID]
		if !ok {
			return store.MonitoredTargetInfo{}, "", fmt.Errorf("servico alvo #%d nao encontrado", targetMonID)
		}
		if cached, ok := statusCache[targetMonID]; ok {
			return info, cached, nil
		}
		targetSrv, err := st.GetServerByID(info.ServerID)
		if err != nil {
			return info, "", err
		}
		svcs, err := client.ListSpecificServices(ctx, targetSrv, []string{info.ServiceName})
		if err != nil {
			return info, "", err
		}
		stVal := "NotFound"
		for _, s := range svcs {
			if strings.EqualFold(s.Name, info.ServiceName) {
				stVal = s.Status
				break
			}
		}
		statusCache[targetMonID] = stVal
		return info, stVal, nil
	}

	var blockErrors []string
	for bi, blk := range blocks {
		if len(blk.Conditions) == 0 {
			continue
		}
		blockPassed := true
		var firstFail string

		for _, cond := range blk.Conditions {
			info, actual, qErr := queryTarget(cond.TargetMonitoredID)
			if qErr != nil {
				blockPassed = false
				firstFail = fmt.Sprintf("Bloco %d: erro ao consultar %s/%s (%v)", bi+1, info.ServerLabel, info.ServiceName, qErr)
				break
			}
			if !EvaluateCondition(cond.Condition, actual) {
				blockPassed = false
				firstFail = fmt.Sprintf("Bloco %d: %s/%s precisa estar %s (atual: %s)", bi+1, info.ServerLabel, info.ServiceName, cond.Condition, actual)
				break
			}
		}

		if blockPassed {
			return nil // OR semantics: one satisfied block allows the action!
		}
		if firstFail != "" {
			blockErrors = append(blockErrors, firstFail)
		}
	}

	return fmt.Errorf("bloqueado para %s: %s", serviceName, strings.Join(blockErrors, " | "))
}
