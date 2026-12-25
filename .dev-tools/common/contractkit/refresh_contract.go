package contractkit

import (
	"fmt"
	"sort"
	"strings"
)

// RefreshEntrypoint represents one registered refresh handler and its observable revision counter.
type RefreshEntrypoint struct {
	Name        string
	Trigger     func() error
	ReadVersion func() (int64, error)
}

// RefreshContractSpec declares the complete set of action-emitted signals, subscribed signals,
// and live refresh entrypoints to audit for ownership completeness and non-silent execution.
type RefreshContractSpec struct {
	ActionEmittedSignals []string
	SubscribedSignals    []string
	Entrypoints          []RefreshEntrypoint
}

// VerifyRefreshOwnership verifies that:
//  1. Every emitted signal is subscribed (zero missing refreshes / 漏收);
//  2. Every subscribed signal is emitted by at least one action (zero dead subscriptions / 死订阅);
//  3. Every registered RefreshEntrypoint succeeds and strictly advances its observable revision
//     (catching silent no-op refresh handlers / 假发空转).
func VerifyRefreshOwnership(spec RefreshContractSpec) error {
	emittedSet, err := buildSignalSet("ActionEmittedSignals", spec.ActionEmittedSignals)
	if err != nil {
		return err
	}
	subscribedSet, err := buildSignalSet("SubscribedSignals", spec.SubscribedSignals)
	if err != nil {
		return err
	}

	var violations []string
	if unsubscribed := diffSignalSets(emittedSet, subscribedSet); len(unsubscribed) > 0 {
		violations = append(violations, "已发射但未被订阅的信号（漏收）: "+strings.Join(unsubscribed, ", "))
	}
	if deadSubs := diffSignalSets(subscribedSet, emittedSet); len(deadSubs) > 0 {
		violations = append(violations, "已订阅但从未发射的孤立信号（死订阅）: "+strings.Join(deadSubs, ", "))
	}

	for idx, ep := range spec.Entrypoints {
		if verr := verifyRefreshEntrypoint(idx, ep); verr != nil {
			violations = append(violations, verr.Error())
		}
	}

	if len(violations) > 0 {
		return fmt.Errorf("刷新归属契约校验失败:\n- %s", strings.Join(violations, "\n- "))
	}
	return nil
}

func buildSignalSet(field string, signals []string) (map[string]bool, error) {
	set := make(map[string]bool, len(signals))
	for _, raw := range signals {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, fmt.Errorf("%s 包含空信号名", field)
		}
		set[trimmed] = true
	}
	return set, nil
}

func diffSignalSets(left, right map[string]bool) []string {
	var diff []string
	for sig := range left {
		if !right[sig] {
			diff = append(diff, sig)
		}
	}
	sort.Strings(diff)
	return diff
}

func verifyRefreshEntrypoint(idx int, ep RefreshEntrypoint) error {
	name := strings.TrimSpace(ep.Name)
	if name == "" {
		name = fmt.Sprintf("entrypoint-%d", idx+1)
	}
	if ep.Trigger == nil || ep.ReadVersion == nil {
		return fmt.Errorf("刷新入口 %q 缺少 Trigger 或 ReadVersion 回调", name)
	}
	before, err := ep.ReadVersion()
	if err != nil {
		return fmt.Errorf("刷新入口 %q 触发前读取版本号失败: %w", name, err)
	}
	if err := ep.Trigger(); err != nil {
		return fmt.Errorf("刷新入口 %q 触发执行失败: %w", name, err)
	}
	after, err := ep.ReadVersion()
	if err != nil {
		return fmt.Errorf("刷新入口 %q 触发后读取版本号失败: %w", name, err)
	}
	if after <= before {
		return fmt.Errorf("刷新入口 %q 疑似静默空转：版本号未严格递增 (before=%d, after=%d)", name, before, after)
	}
	return nil
}
