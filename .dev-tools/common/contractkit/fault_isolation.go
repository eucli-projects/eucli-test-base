package contractkit

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"eucli-test-base-devtools/common/toolutil"
)

// BlastRadiusItem represents one domain record stored inside an isolated test workspace.
type BlastRadiusItem struct {
	ID      string
	Content string
}

// BlastRadiusAdapter bridges a multi-item loader/writer to verify single-item fault isolation.
type BlastRadiusAdapter struct {
	SeedHealthy          func(workDir string, item BlastRadiusItem) error
	InjectCorruption     func(workDir string, corruptID string) error
	RemoveOptionalSubdir func(workDir string) error
	LoadAll              func(workDir string) (items []BlastRadiusItem, itemErrors []error, fatalErr error)
	CreateNew            func(workDir string, item BlastRadiusItem) error
	HealthyItems         []BlastRadiusItem
	CorruptID            string
	NewItem              BlastRadiusItem
}

// VerifyBlastRadiusIsolation asserts that a single corrupted item and a missing optional subdir:
// 1. Do NOT wipe or break reads of healthy sibling items (zero allergic full-collapse);
// 2. Surface an explicit per-item error diagnostic (never silently swallowed);
// 3. Keep core create/save flows for new healthy items fully operational.
func VerifyBlastRadiusIsolation(adapter BlastRadiusAdapter) error {
	if err := validateBlastRadiusAdapter(&adapter); err != nil {
		return err
	}

	workDir, err := os.MkdirTemp("", "contractkit-fault-*")
	if err != nil {
		return fmt.Errorf("创建故障隔离临时目录失败: %w", err)
	}
	defer func() { _ = toolutil.RemoveAllWithRetry(workDir) }()

	for _, item := range adapter.HealthyItems {
		if err := adapter.SeedHealthy(workDir, item); err != nil {
			return fmt.Errorf("写入健康样本 %q 失败: %w", item.ID, err)
		}
	}

	if err := assertBaselineHealthyLoad(workDir, adapter); err != nil {
		return err
	}

	if err := adapter.InjectCorruption(workDir, adapter.CorruptID); err != nil {
		return fmt.Errorf("注入单项损坏样本 %q 失败: %w", adapter.CorruptID, err)
	}
	if adapter.RemoveOptionalSubdir != nil {
		if err := adapter.RemoveOptionalSubdir(workDir); err != nil {
			return fmt.Errorf("移除可选子目录失败: %w", err)
		}
	}

	if err := assertIsolatedFaultRead(workDir, adapter, adapter.HealthyItems); err != nil {
		return err
	}

	if err := adapter.CreateNew(workDir, adapter.NewItem); err != nil {
		return fmt.Errorf("存在单项损坏时核心新增/保存操作失败（过敏性联锁阻塞）: %w", err)
	}

	expectedAfterWrite := append(append([]BlastRadiusItem(nil), adapter.HealthyItems...), adapter.NewItem)
	return assertIsolatedFaultRead(workDir, adapter, expectedAfterWrite)
}

func validateBlastRadiusAdapter(adapter *BlastRadiusAdapter) error {
	if adapter.SeedHealthy == nil || adapter.InjectCorruption == nil || adapter.LoadAll == nil || adapter.CreateNew == nil {
		return errors.New("BlastRadiusAdapter 必须提供 SeedHealthy、InjectCorruption、LoadAll 与 CreateNew 回调")
	}
	if len(adapter.HealthyItems) == 0 {
		adapter.HealthyItems = []BlastRadiusItem{
			{ID: "healthy-alpha", Content: "alpha-payload"},
			{ID: "healthy-beta", Content: "beta-payload"},
		}
	}
	if strings.TrimSpace(adapter.CorruptID) == "" {
		adapter.CorruptID = "corrupt-sibling"
	}
	if strings.TrimSpace(adapter.NewItem.ID) == "" {
		adapter.NewItem = BlastRadiusItem{ID: "post-fault-created", Content: "created-while-corrupt-present"}
	}
	return nil
}

func assertBaselineHealthyLoad(workDir string, adapter BlastRadiusAdapter) error {
	items, itemErrs, fatalErr := adapter.LoadAll(workDir)
	if fatalErr != nil {
		return fmt.Errorf("健康基线加载发生致命错误: %w", fatalErr)
	}
	if len(itemErrs) > 0 {
		return fmt.Errorf("健康基线加载出现意外单项错误 (%d 项，首个: %w)", len(itemErrs), itemErrs[0])
	}
	return assertItemsPresent(items, adapter.HealthyItems, "健康基线")
}

func assertIsolatedFaultRead(workDir string, adapter BlastRadiusAdapter, want []BlastRadiusItem) error {
	items, itemErrs, fatalErr := adapter.LoadAll(workDir)
	if fatalErr != nil {
		return fmt.Errorf("单项损坏引发整体加载过敏性坍塌: %w", fatalErr)
	}
	if err := assertItemsPresent(items, want, "单项故障后"); err != nil {
		return err
	}
	if len(itemErrs) == 0 {
		return fmt.Errorf("损坏条目 %q 被静默吞掉，未暴露显式错误诊断", adapter.CorruptID)
	}
	return nil
}

func assertItemsPresent(got, want []BlastRadiusItem, phase string) error {
	byID := make(map[string]string, len(got))
	for _, it := range got {
		byID[it.ID] = it.Content
	}
	for _, w := range want {
		content, ok := byID[w.ID]
		if !ok {
			return fmt.Errorf("%s 健康条目 %q 丢失（疑似发生过敏性整库清空）", phase, w.ID)
		}
		if content != w.Content {
			return fmt.Errorf("%s 健康条目 %q 内容被篡改: got=%q want=%q", phase, w.ID, content, w.Content)
		}
	}
	return nil
}
