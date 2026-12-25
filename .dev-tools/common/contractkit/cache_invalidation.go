package contractkit

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
)

// CacheSnapshot captures a derived cached view alongside its invalidation token
// (e.g. immutable reference identity, monotonic revision, or content hash).
type CacheSnapshot struct {
	Token string
	Value string
}

// CacheMutationStep describes one state mutation and the expected change in the derived view.
type CacheMutationStep struct {
	Name            string
	Mutate          func() error
	ExpectSubstring string
	ValidateValue   func(before, after string) error
}

// CacheInvalidationAdapter bridges a mutable store and its derived cache under verification.
type CacheInvalidationAdapter struct {
	ReadDerived         func() (CacheSnapshot, error)
	Steps               []CacheMutationStep
	AllowUnchangedValue bool
}

// VerifyCacheInvalidation asserts that every state mutation immediately advances the cache
// invalidation token and updates the derived view (catching in-place mutation bugs where
// reference-keyed caches silently serve stale snapshots).
func VerifyCacheInvalidation(adapter CacheInvalidationAdapter) error {
	if adapter.ReadDerived == nil {
		return errors.New("CacheInvalidationAdapter 缺少 ReadDerived 回调")
	}
	if len(adapter.Steps) == 0 {
		return errors.New("CacheInvalidationAdapter 至少需要一个变更步骤 Steps")
	}

	prev, err := adapter.ReadDerived()
	if err != nil {
		return fmt.Errorf("读取初始缓存视图失败: %w", err)
	}
	if strings.TrimSpace(prev.Token) == "" {
		return errors.New("初始缓存快照 Token 不能为空（须暴露可观测的引用/版本失效依据）")
	}

	for idx, step := range adapter.Steps {
		if err := verifySingleCacheStep(idx, step, &prev, adapter); err != nil {
			return err
		}
	}
	return nil
}

func verifySingleCacheStep(idx int, step CacheMutationStep, prev *CacheSnapshot, adapter CacheInvalidationAdapter) error {
	label := strings.TrimSpace(step.Name)
	if label == "" {
		label = fmt.Sprintf("step-%d", idx+1)
	}
	if step.Mutate == nil {
		return fmt.Errorf("步骤 %q 缺少 Mutate 回调", label)
	}
	if err := step.Mutate(); err != nil {
		return fmt.Errorf("步骤 %q 执行状态变更失败: %w", label, err)
	}
	next, err := adapter.ReadDerived()
	if err != nil {
		return fmt.Errorf("步骤 %q 变更后读取派生视图失败: %w", label, err)
	}
	if strings.TrimSpace(next.Token) == "" {
		return fmt.Errorf("步骤 %q 变更后缓存 Token 为空", label)
	}
	if next.Token == prev.Token {
		return fmt.Errorf("步骤 %q 疑似发生原地修改：状态已变更但缓存失效依据 Token 未变化 (%q)", label, next.Token)
	}
	if err := validateDerivedCacheValue(label, prev.Value, next.Value, step, adapter.AllowUnchangedValue); err != nil {
		return err
	}
	*prev = next
	return nil
}

func validateDerivedCacheValue(label, before, after string, step CacheMutationStep, allowUnchanged bool) error {
	if step.ExpectSubstring != "" && !strings.Contains(after, step.ExpectSubstring) {
		return fmt.Errorf("步骤 %q 派生缓存视图未反映变更（未包含 %q，got=%q）", label, step.ExpectSubstring, after)
	}
	if step.ValidateValue != nil {
		if err := step.ValidateValue(before, after); err != nil {
			return fmt.Errorf("步骤 %q 派生缓存视图校验失败: %w", label, err)
		}
		return nil
	}
	if step.ExpectSubstring == "" && !allowUnchanged && after == before {
		return fmt.Errorf("步骤 %q 派生缓存视图返回陈旧结果（变更前后完全一致: %q）", label, after)
	}
	return nil
}

// VerifyCacheInvalidationSequence runs a deterministic seeded sequence of generated mutations
// through VerifyCacheInvalidation to catch multi-step delayed cache staleness.
func VerifyCacheInvalidationSequence(
	seed uint64,
	rounds int,
	readDerived func() (CacheSnapshot, error),
	generators []func(rng *rand.Rand) CacheMutationStep,
) error {
	if rounds <= 0 {
		return fmt.Errorf("序列验证轮次 rounds 必须为正整数，收到 %d", rounds)
	}
	if len(generators) == 0 {
		return errors.New("序列验证至少需要一个步骤生成器 generators")
	}

	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	steps := make([]CacheMutationStep, 0, rounds)
	for i := 0; i < rounds; i++ {
		gen := generators[rng.IntN(len(generators))]
		steps = append(steps, gen(rng))
	}
	return VerifyCacheInvalidation(CacheInvalidationAdapter{
		ReadDerived: readDerived,
		Steps:       steps,
	})
}
