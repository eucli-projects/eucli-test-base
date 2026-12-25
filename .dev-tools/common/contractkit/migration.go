package contractkit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"eucli-test-base-devtools/common/toolutil"
)

// MigrationAdapter bridges a versioned storage migrator and backup/restore flow.
type MigrationAdapter struct {
	FromVersion        int
	ToVersion          int
	SeedLegacy         func(workDir string) error
	ReadVersion        func(workDir string) (int, error)
	VerifyLegacyIntact func(workDir string) error
	VerifyTargetIntact func(workDir string) error
	Migrate            func(workDir string, targetVersion int, failAtStep int) error
	Backup             func(workDir, backupDir string) error
	Restore            func(backupDir, workDir string) error
	TamperBackup       func(backupDir string) error
}

// VerifyMigrationSafety executes three isolated drills:
// 1. Sequential multi-step upgrade from frozen legacy FromVersion -> ToVersion;
// 2. Mid-migration injected failure verifying explicit error + zero dirty half-upgraded state;
// 3. Backup -> byte-identical restore -> tampered backup explicit rejection (never silent continue).
func VerifyMigrationSafety(adapter MigrationAdapter) error {
	if err := validateMigrationAdapter(adapter); err != nil {
		return err
	}

	root, err := os.MkdirTemp("", "contractkit-migration-*")
	if err != nil {
		return fmt.Errorf("创建迁移演练临时目录失败: %w", err)
	}
	defer func() { _ = toolutil.RemoveAllWithRetry(root) }()

	if err := drillSequentialUpgrade(filepath.Join(root, "upgrade"), adapter); err != nil {
		return err
	}
	if err := drillMidMigrationRollback(filepath.Join(root, "rollback"), adapter); err != nil {
		return err
	}
	return drillBackupRestoreAndTamper(filepath.Join(root, "recovery"), adapter)
}

func validateMigrationAdapter(a MigrationAdapter) error {
	if a.ToVersion <= a.FromVersion {
		return fmt.Errorf("目标版本 ToVersion (%d) 必须大于初始版本 FromVersion (%d)", a.ToVersion, a.FromVersion)
	}
	if a.SeedLegacy == nil || a.ReadVersion == nil || a.VerifyLegacyIntact == nil ||
		a.VerifyTargetIntact == nil || a.Migrate == nil || a.Backup == nil || a.Restore == nil {
		return errors.New("MigrationAdapter 缺少必需回调（SeedLegacy/ReadVersion/VerifyLegacyIntact/VerifyTargetIntact/Migrate/Backup/Restore）")
	}
	return nil
}

func drillSequentialUpgrade(dir string, adapter MigrationAdapter) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := adapter.SeedLegacy(dir); err != nil {
		return fmt.Errorf("顺序升级演练：写入旧版样本失败: %w", err)
	}
	if err := assertPersistedVersion(dir, adapter.ReadVersion, adapter.FromVersion, "升级前"); err != nil {
		return err
	}
	if err := adapter.VerifyLegacyIntact(dir); err != nil {
		return fmt.Errorf("顺序升级演练：旧版样本初始校验失败: %w", err)
	}
	if err := adapter.Migrate(dir, adapter.ToVersion, 0); err != nil {
		return fmt.Errorf("顺序升级 v%d->v%d 失败: %w", adapter.FromVersion, adapter.ToVersion, err)
	}
	if err := assertPersistedVersion(dir, adapter.ReadVersion, adapter.ToVersion, "升级后"); err != nil {
		return err
	}
	if err := adapter.VerifyTargetIntact(dir); err != nil {
		return fmt.Errorf("升级后目标版本数据完整性校验失败: %w", err)
	}
	return nil
}

func drillMidMigrationRollback(dir string, adapter MigrationAdapter) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := adapter.SeedLegacy(dir); err != nil {
		return fmt.Errorf("故障回滚演练：写入旧版样本失败: %w", err)
	}
	beforeFP, err := toolutil.DirFingerprint(dir)
	if err != nil {
		return fmt.Errorf("故障回滚演练：采集升级前指纹失败: %w", err)
	}

	failStep := adapter.ToVersion
	if adapter.ToVersion-adapter.FromVersion >= 2 {
		failStep = adapter.FromVersion + 2
	}
	if err := adapter.Migrate(dir, adapter.ToVersion, failStep); err == nil {
		return fmt.Errorf("迁移在注入失败步骤 v%d 时未显式报错", failStep)
	}

	if err := assertPersistedVersion(dir, adapter.ReadVersion, adapter.FromVersion, "失败回滚后"); err != nil {
		return err
	}
	if err := adapter.VerifyLegacyIntact(dir); err != nil {
		return fmt.Errorf("迁移失败后旧版数据受损: %w", err)
	}
	afterFP, err := toolutil.DirFingerprint(dir)
	if err != nil {
		return fmt.Errorf("故障回滚演练：采集回滚后指纹失败: %w", err)
	}
	if diffs := toolutil.DiffFingerprints(beforeFP, afterFP); len(diffs) > 0 {
		return fmt.Errorf("迁移失败遗留半升级脏状态: %s", strings.Join(diffs, "; "))
	}
	return nil
}

func drillBackupRestoreAndTamper(baseDir string, adapter MigrationAdapter) error {
	srcDir := filepath.Join(baseDir, "source")
	backupDir := filepath.Join(baseDir, "backup")
	restoreDir := filepath.Join(baseDir, "restore-clean")
	tamperRestoreDir := filepath.Join(baseDir, "restore-tampered")
	for _, d := range []string{srcDir, backupDir, restoreDir, tamperRestoreDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	if err := adapter.SeedLegacy(srcDir); err != nil {
		return fmt.Errorf("备恢复演练：写入旧版样本失败: %w", err)
	}
	if err := adapter.Migrate(srcDir, adapter.ToVersion, 0); err != nil {
		return fmt.Errorf("备恢复演练：升级源库失败: %w", err)
	}
	srcFP, err := toolutil.DirFingerprint(srcDir)
	if err != nil {
		return err
	}

	if err := adapter.Backup(srcDir, backupDir); err != nil {
		return fmt.Errorf("创建备份失败: %w", err)
	}
	backupFP, err := toolutil.DirFingerprint(backupDir)
	if err != nil {
		return err
	}
	if len(backupFP) == 0 {
		return errors.New("备份目录为空，未产出任何备份文件")
	}

	if err := adapter.Restore(backupDir, restoreDir); err != nil {
		return fmt.Errorf("正常备份恢复失败: %w", err)
	}
	if err := assertPersistedVersion(restoreDir, adapter.ReadVersion, adapter.ToVersion, "恢复后"); err != nil {
		return err
	}
	if err := adapter.VerifyTargetIntact(restoreDir); err != nil {
		return fmt.Errorf("恢复后数据完整性校验失败: %w", err)
	}
	restoredFP, err := toolutil.DirFingerprint(restoreDir)
	if err != nil {
		return err
	}
	if diffs := toolutil.DiffFingerprints(srcFP, restoredFP); len(diffs) > 0 {
		return fmt.Errorf("备份恢复结果与源目录未逐字节一致: %s", strings.Join(diffs, "; "))
	}

	if err := tamperBackupDir(backupDir, adapter.TamperBackup); err != nil {
		return fmt.Errorf("篡改备份演练准备失败: %w", err)
	}
	if err := adapter.Restore(backupDir, tamperRestoreDir); err == nil {
		return errors.New("篡改后的备份被静默接受，未触发显式完整性校验失败")
	}
	return nil
}

func assertPersistedVersion(dir string, readFn func(string) (int, error), want int, phase string) error {
	got, err := readFn(dir)
	if err != nil {
		return fmt.Errorf("%s读取版本号失败: %w", phase, err)
	}
	if got != want {
		return fmt.Errorf("%s版本号不符: got=v%d want=v%d", phase, got, want)
	}
	return nil
}

func tamperBackupDir(backupDir string, custom func(string) error) error {
	if custom != nil {
		return custom(backupDir)
	}
	var files []string
	err := filepath.WalkDir(backupDir, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return werr
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	if len(files) == 0 {
		return errors.New("备份目录无可篡改文件")
	}
	target := files[0]
	raw, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		raw = []byte("tampered")
	} else {
		raw[0] ^= 0xFF
	}
	return os.WriteFile(target, raw, 0o644)
}
