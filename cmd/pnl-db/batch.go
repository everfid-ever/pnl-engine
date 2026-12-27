package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application"
	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func runBatch(ctx context.Context, account, rulesPath, dir, dsn string, timeout, interval time.Duration, out, stderr io.Writer) error {
	if dsn == "" {
		return fmt.Errorf("PNL_MYSQL_DSN is required")
	}
	rules, err := conf.LoadRules(rulesPath)
	if err != nil {
		return err
	}
	// 同一进程每次只执行一轮。连接失败、超时和输出失败均在下轮重新读取已提交版本。
	if err := ctx.Err(); err != nil {
		return err
	}
	for ctx.Err() == nil {
		round, cancel := context.WithTimeout(ctx, timeout)
		provider, cleanup, err := application.NewProvider(round, conf.Config{DSN: dsn, Rules: rules})
		if err == nil {
			err = provider.MaintenanceService.Batch(round, account, func(result portfolio.BatchResult) error {
				return saveBatch(round, dir, result, out)
			})
			cleanup()
		}
		cancel()
		if interval == 0 {
			return err
		}
		if err != nil && ctx.Err() == nil {
			fmt.Fprintln(stderr, err)
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return nil
}

// saveBatch 以账户和发布身份命名，重复运行只核对已存在的结果。
// 同目录临时文件完成写入和同步后才原子替换，崩溃不会暴露半份报告。
func saveBatch(ctx context.Context, dir string, result portfolio.BatchResult, out io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	name := fmt.Sprintf("%s-%d-%s.json", result.AccountID, result.DataVersion, result.PublicationHash)
	path := filepath.Join(dir, name)
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	reused := bytes.Equal(existing, data)
	if !reused {
		file, err := os.CreateTemp(dir, ".batch-*")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		if _, err = file.Write(data); err == nil {
			err = file.Sync()
		}
		if closeErr := file.Close(); err != nil || closeErr != nil {
			return errors.Join(err, closeErr)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.Rename(file.Name(), path); err != nil {
			return err
		}
	}
	// 新建账户还没有发布边界，省略恢复字段。
	var recovery *portfolio.RecoveryResult
	if result.Recovery.Verified {
		recovery = &result.Recovery
	}
	return json.NewEncoder(out).Encode(struct {
		Account  string                    `json:"account_id"`
		Version  uint64                    `json:"data_version,string"`
		Path     string                    `json:"path"`
		Windows  int                       `json:"windows"`
		Reused   bool                      `json:"reused"`
		Recovery *portfolio.RecoveryResult `json:"recovery,omitempty"`
	}{result.AccountID, result.DataVersion, path, len(result.Reports), reused, recovery})
}
