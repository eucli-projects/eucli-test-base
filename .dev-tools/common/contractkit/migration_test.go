package contractkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"eucli-test-base-devtools/common/toolutil"
)

type sampleMigratedDoc struct {
	Version int      `json:"version"`
	Records []string `json:"records"`
	Index   int      `json:"index,omitempty"`
}

func makeSampleMigrationAdapter(dirtyOnFail, skipBackupVerify bool) MigrationAdapter {
	dataPath := func(dir string) string { return filepath.Join(dir, "store.json") }
	readDoc := func(dir string) (sampleMigratedDoc, error) {
		raw, err := os.ReadFile(dataPath(dir))
		if err != nil {
			return sampleMigratedDoc{}, err
		}
		var doc sampleMigratedDoc
		return doc, json.Unmarshal(raw, &doc)
	}
	writeDoc := func(dir string, doc sampleMigratedDoc) error {
		raw, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		return toolutil.AtomicWriteFile(dataPath(dir), raw, 0o644)
	}

	return MigrationAdapter{
		FromVersion: 1,
		ToVersion:   3,
		SeedLegacy: func(workDir string) error {
			return writeDoc(workDir, sampleMigratedDoc{Version: 1, Records: []string{"alpha", "beta"}})
		},
		ReadVersion: func(workDir string) (int, error) {
			doc, err := readDoc(workDir)
			return doc.Version, err
		},
		VerifyLegacyIntact: func(workDir string) error {
			doc, err := readDoc(workDir)
			if err != nil {
				return err
			}
			if doc.Version != 1 || len(doc.Records) != 2 || doc.Records[0] != "alpha" {
				return fmt.Errorf("legacy doc damaged: %+v", doc)
			}
			return nil
		},
		VerifyTargetIntact: func(workDir string) error {
			doc, err := readDoc(workDir)
			if err != nil {
				return err
			}
			if doc.Version != 3 || len(doc.Records) != 2 || doc.Index != 2 {
				return fmt.Errorf("target doc incomplete: %+v", doc)
			}
			return nil
		},
		Migrate: func(workDir string, targetVersion int, failAtStep int) error {
			doc, err := readDoc(workDir)
			if err != nil {
				return err
			}
			staged := doc
			for step := staged.Version + 1; step <= targetVersion; step++ {
				if step == failAtStep {
					if dirtyOnFail {
						// Buggy migrator leaves partial step persisted on disk!
						_ = writeDoc(workDir, staged)
					}
					return fmt.Errorf("injected migration failure at step v%d", step)
				}
				staged.Version = step
				if step == 3 {
					staged.Index = len(staged.Records)
				}
				if dirtyOnFail {
					if err := writeDoc(workDir, staged); err != nil {
						return err
					}
				}
			}
			return writeDoc(workDir, staged)
		},
		Backup: func(workDir, backupDir string) error {
			raw, err := os.ReadFile(dataPath(workDir))
			if err != nil {
				return err
			}
			if err := toolutil.AtomicWriteFile(filepath.Join(backupDir, "store.json"), raw, 0o644); err != nil {
				return err
			}
			sum, err := toolutil.FileSHA256(filepath.Join(backupDir, "store.json"))
			if err != nil {
				return err
			}
			return toolutil.AtomicWriteFile(filepath.Join(backupDir, "manifest.sha256"), []byte(sum+"\n"), 0o644)
		},
		Restore: func(backupDir, workDir string) error {
			raw, err := os.ReadFile(filepath.Join(backupDir, "store.json"))
			if err != nil {
				return err
			}
			if !skipBackupVerify {
				wantSumRaw, err := os.ReadFile(filepath.Join(backupDir, "manifest.sha256"))
				if err != nil {
					return err
				}
				gotSum, err := toolutil.FileSHA256(filepath.Join(backupDir, "store.json"))
				if err != nil {
					return err
				}
				if gotSum+"\n" != string(wantSumRaw) {
					return errors.New("backup checksum mismatch")
				}
			}
			return toolutil.AtomicWriteFile(dataPath(workDir), raw, 0o644)
		},
	}
}

func TestVerifyMigrationSafetyPositive(t *testing.T) {
	if err := VerifyMigrationSafety(makeSampleMigrationAdapter(false, false)); err != nil {
		t.Fatalf("atomic migrator with checksummed backup should pass, got: %v", err)
	}
}

func TestVerifyMigrationSafetyNegativeProofs(t *testing.T) {
	t.Run("catches dirty half-upgraded state on mid-migration failure", func(t *testing.T) {
		if err := VerifyMigrationSafety(makeSampleMigrationAdapter(true, false)); err == nil {
			t.Fatal("expected dirty half-upgraded migrator to fail VerifyMigrationSafety")
		}
	})

	t.Run("catches silent restore of tampered backup", func(t *testing.T) {
		if err := VerifyMigrationSafety(makeSampleMigrationAdapter(false, true)); err == nil {
			t.Fatal("expected unverified tamper-accepting restorer to fail VerifyMigrationSafety")
		}
	})

	t.Run("catches empty backup implementation", func(t *testing.T) {
		ad := makeSampleMigrationAdapter(false, false)
		ad.Backup = func(_, _ string) error { return nil }
		if err := VerifyMigrationSafety(ad); err == nil {
			t.Fatal("expected no-op empty backup to fail VerifyMigrationSafety")
		}
	})
}
