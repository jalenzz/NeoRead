package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"neoread.local/server/internal/neoread"
)

type readerMigrationState struct {
	Status        string `json:"status"`
	Source        string `json:"source,omitempty"`
	Library       string `json:"library,omitempty"`
	External      bool   `json:"external,omitempty"`
	LegacyCleanup *struct {
		Status string `json:"status"`
	} `json:"legacyCleanup,omitempty"`
}

type migrationJournal struct {
	SchemaVersion           int                       `json:"schemaVersion"`
	ReaderMigrationDecision string                    `json:"readerMigrationDecision,omitempty"`
	Migrations              map[string]map[string]any `json:"migrations"`
}

func detectReaderMigration(appData, userData string) (string, error) {
	target := filepath.Join(userData, "migrations.json")
	data, err := os.ReadFile(target)
	if err == nil {
		var file migrationJournal
		if err := json.Unmarshal(data, &file); err != nil || file.SchemaVersion != 1 || file.Migrations == nil {
			return "", fmt.Errorf("无法读取迁移记录，未改动旧数据")
		}
		if file.ReaderMigrationDecision == "declined" {
			return "declined", nil
		}
		if raw, exists := file.Migrations["reader-to-neoread"]; exists {
			status, _ := raw["status"].(string)
			switch status {
			case "copying", "verified":
				return "resume", nil
			case "completed", "not-needed":
				return "none", nil
			default:
				return "", fmt.Errorf("无法读取迁移记录，未改动旧数据")
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("无法读取迁移记录，未改动旧数据")
	}

	hasData := func(root string) (bool, error) {
		for _, name := range []string{"library-location.json", "library", "proxy-settings.json"} {
			_, statErr := os.Lstat(filepath.Join(root, name))
			if statErr == nil {
				return true, nil
			}
			if !errors.Is(statErr, os.ErrNotExist) {
				return false, statErr
			}
		}
		return false, nil
	}

	hasNew, err := hasData(userData)
	if err != nil {
		return "", fmt.Errorf("无法检查旧 Reader 数据，未改动旧数据")
	}
	if hasNew {
		return "none", nil
	}
	hasLegacy, err := hasData(filepath.Join(appData, "Reader"))
	if err != nil {
		return "", fmt.Errorf("无法检查旧 Reader 数据，未改动旧数据")
	}
	if hasLegacy {
		return "required", nil
	}
	return "none", nil
}

func declineReaderMigration(userData string) error {
	target := filepath.Join(userData, "migrations.json")
	var raw map[string]any
	data, err := os.ReadFile(target)
	if err == nil {
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("迁移记录损坏或版本不受支持")
		}
		version, ok := raw["schemaVersion"].(float64)
		migrations, okMig := raw["migrations"].(map[string]any)
		if !ok || version != 1 || !okMig || migrations == nil {
			return fmt.Errorf("迁移记录损坏或版本不受支持")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		raw = map[string]any{
			"schemaVersion": 1,
			"migrations":    map[string]any{},
		}
	} else {
		return err
	}
	raw["readerMigrationDecision"] = "declined"
	if err := os.MkdirAll(userData, 0o700); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	temporary := filepath.Join(userData, ".migrations."+hex.EncodeToString(suffix)+".tmp")
	if err := os.WriteFile(temporary, payload, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temporary, target); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

// runMigration runs a Reader data step in this process. Canceling ctx stops
// waiting for it; the step itself ends with the process, as the separate
// migration command did when it was killed.
func runMigration(ctx context.Context, step func() (*neoread.ReaderMigration, error)) (readerMigrationState, error) {
	type outcome struct {
		result *neoread.ReaderMigration
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				done <- outcome{err: fmt.Errorf("迁移尚未完成")}
			}
		}()
		result, err := step()
		done <- outcome{result, err}
	}()
	var out outcome
	select {
	case out = <-done:
	case <-ctx.Done():
		return readerMigrationState{}, ctx.Err()
	}
	if out.err != nil {
		return readerMigrationState{}, out.err
	}
	data, err := json.Marshal(out.result)
	if err != nil {
		return readerMigrationState{}, err
	}
	var result readerMigrationState
	if err := json.Unmarshal(data, &result); err != nil {
		return readerMigrationState{}, fmt.Errorf("迁移尚未完成")
	}
	if result.Status != "completed" && result.Status != "not-needed" {
		return readerMigrationState{}, fmt.Errorf("迁移尚未完成")
	}
	return result, nil
}

func migrateReaderData(ctx context.Context, appData, userData string, diagnostics *diagnosticLogs) (readerMigrationState, error) {
	started := time.Now()
	diagnostics.record("migration.start", "")
	source := filepath.Join(appData, "Reader")
	result, err := runMigration(ctx, func() (*neoread.ReaderMigration, error) {
		return neoread.MigrateReaderData(source, userData)
	})
	durationMs := time.Since(started).Milliseconds()
	if err != nil {
		if ctx.Err() != nil {
			diagnostics.recordEntry("desktop", "info", "migration.cancelled", "", map[string]any{
				"durationMs": durationMs,
				"reasonCode": "desktop_quit",
			})
		} else {
			diagnostics.recordEntry("desktop", "error", "migration.failed", err.Error(), map[string]any{
				"durationMs": durationMs,
			})
		}
		return readerMigrationState{}, err
	}
	diagnostics.recordEntry("desktop", "info", "migration.finish", "", map[string]any{
		"status":     result.Status,
		"durationMs": durationMs,
	})
	return result, nil
}

func confirmReaderMigrationDialog(parent *mygo.Window, resume bool) bool {
	message := "发现旧版 Reader 数据，是否迁移到 NeoRead？"
	detail := "将复制旧版书库和配置到 NeoRead，原数据不会被删除。"
	button := "立即迁移"
	if resume {
		message = "继续迁移旧版 Reader 数据？"
		detail = "上次迁移尚未完成，是否继续迁移到 NeoRead？"
		button = "继续迁移"
	}
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  parent,
		Type:    mygo.MessageQuestion,
		Message: message,
		Detail:  detail,
		Buttons: []string{button, "暂不迁移"},
	})
	return err == nil && answer.Button == 0
}

func promptLegacyCleanup(parent *mygo.Window, appData, userData string, migration readerMigrationState) {
	if migration.Status != "completed" || migration.LegacyCleanup == nil || migration.LegacyCleanup.Status != "pending" {
		return
	}
	source := filepath.Join(appData, "Reader")
	extra := ""
	if migration.External {
		extra = "\n\n外置自定义书库的旧副本不会被删除。"
	}
	detail := fmt.Sprintf("可以清理旧的阅读数据来释放空间，旧版 Reader App 请自行卸载。\n\n“立即清理”只会删除已迁移的旧书库和配置，缓存、日志和其他未迁移文件会保留。\n\n旧数据目录：%s%s", source, extra)
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  parent,
		Type:    mygo.MessageInfo,
		Title:   "迁移已完成",
		Message: "你的书库和配置已迁移到 NeoRead",
		Detail:  detail,
		Buttons: []string{"稍后清理", "立即清理"},
	})
	if err != nil {
		return
	}
	action := "keep"
	if answer.Button == 1 {
		action = "delete"
	}
	if _, err := runMigration(context.Background(), func() (*neoread.ReaderMigration, error) {
		return neoread.CleanupReaderData(source, userData, action)
	}); err != nil {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  parent,
			Type:    mygo.MessageWarning,
			Message: "旧数据清理未完成",
			Detail:  fmt.Sprintf("%s\n\nNeoRead 的迁移结果不受影响。请检查旧目录后手动处理：%s", err.Error(), source),
			Buttons: []string{"知道了"},
		})
	}
}
