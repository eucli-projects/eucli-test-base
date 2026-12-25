package contractkit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seedJSONItem(workDir string, item BlastRadiusItem) error {
	itemsDir := filepath.Join(workDir, "items")
	if err := os.MkdirAll(itemsDir, 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(itemsDir, item.ID+".json"), raw, 0o644)
}

func injectCorruptJSONItem(workDir, corruptID string) error {
	itemsDir := filepath.Join(workDir, "items")
	if err := os.MkdirAll(itemsDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(itemsDir, corruptID+".json"), []byte("{not-valid-json"), 0o644)
}

func loadResilientItems(workDir string) ([]BlastRadiusItem, []error, error) {
	itemsDir := filepath.Join(workDir, "items")
	entries, err := os.ReadDir(itemsDir)
	if err != nil {
		return nil, nil, err
	}
	var items []BlastRadiusItem
	var itemErrs []error
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(itemsDir, e.Name()))
		if rerr != nil {
			itemErrs = append(itemErrs, rerr)
			continue
		}
		var it BlastRadiusItem
		if uerr := json.Unmarshal(raw, &it); uerr != nil {
			itemErrs = append(itemErrs, fmt.Errorf("corrupt %s: %w", e.Name(), uerr))
			continue
		}
		items = append(items, it)
	}
	return items, itemErrs, nil
}

func TestVerifyBlastRadiusIsolationPositive(t *testing.T) {
	adapter := BlastRadiusAdapter{
		SeedHealthy:      seedJSONItem,
		InjectCorruption: injectCorruptJSONItem,
		RemoveOptionalSubdir: func(workDir string) error {
			return os.RemoveAll(filepath.Join(workDir, "optional-cache"))
		},
		LoadAll:   loadResilientItems,
		CreateNew: seedJSONItem,
	}
	if err := VerifyBlastRadiusIsolation(adapter); err != nil {
		t.Fatalf("resilient per-item loader should pass VerifyBlastRadiusIsolation, got: %v", err)
	}
}

func TestVerifyBlastRadiusIsolationNegativeProofs(t *testing.T) {
	t.Run("catches allergic full-wipe collapse on single corrupt file", func(t *testing.T) {
		allergicLoad := func(workDir string) ([]BlastRadiusItem, []error, error) {
			items, errs, fatal := loadResilientItems(workDir)
			if fatal != nil {
				return nil, nil, fatal
			}
			if len(errs) > 0 {
				// Anti-pattern: returns empty slice / fatal collapse wiping all healthy siblings.
				return nil, nil, errs[0]
			}
			return items, nil, nil
		}
		err := VerifyBlastRadiusIsolation(BlastRadiusAdapter{
			SeedHealthy:      seedJSONItem,
			InjectCorruption: injectCorruptJSONItem,
			LoadAll:          allergicLoad,
			CreateNew:        seedJSONItem,
		})
		if err == nil {
			t.Fatal("expected allergic full-collapse loader to fail VerifyBlastRadiusIsolation")
		}
	})

	t.Run("catches silent swallowing of corrupted item without diagnostic", func(t *testing.T) {
		silentLoad := func(workDir string) ([]BlastRadiusItem, []error, error) {
			items, _, fatal := loadResilientItems(workDir)
			return items, nil, fatal
		}
		err := VerifyBlastRadiusIsolation(BlastRadiusAdapter{
			SeedHealthy:      seedJSONItem,
			InjectCorruption: injectCorruptJSONItem,
			LoadAll:          silentLoad,
			CreateNew:        seedJSONItem,
		})
		if err == nil {
			t.Fatal("expected silent-drop loader without explicit error diagnostic to fail")
		}
	})

	t.Run("catches write path broken when corrupt sibling exists", func(t *testing.T) {
		brokenWrite := func(workDir string, item BlastRadiusItem) error {
			_, errs, _ := loadResilientItems(workDir)
			if len(errs) > 0 {
				return fmt.Errorf("cannot write while corrupt file exists: %w", errs[0])
			}
			return seedJSONItem(workDir, item)
		}
		err := VerifyBlastRadiusIsolation(BlastRadiusAdapter{
			SeedHealthy:      seedJSONItem,
			InjectCorruption: injectCorruptJSONItem,
			LoadAll:          loadResilientItems,
			CreateNew:        brokenWrite,
		})
		if err == nil {
			t.Fatal("expected broken CreateNew under single-item fault to fail")
		}
	})
}
