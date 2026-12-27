// pnl-db 只提供显式数据库维护，普通请求不自动迁移或重建。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application"
	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string, out, stderr io.Writer, getenv func(string) string) error {
	if len(args) == 0 || (args[0] != "migrate" && args[0] != "rebuild" && args[0] != "verify-recovery" && args[0] != "batch") {
		return fmt.Errorf("usage: pnl-db migrate | rebuild | verify-recovery --account ID [--rules FILE] [--timeout 2m] | batch [--account ID] [--interval 1h] [--dir PATH]; DSN: PNL_MYSQL_DSN")
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(stderr)
	timeout := f.Duration("timeout", 2*time.Minute, "operation timeout")
	var account, rulesPath, dir string
	var interval time.Duration
	if args[0] == "batch" {
		f.DurationVar(&interval, "interval", 0, "wait between runs, zero runs once")
		f.StringVar(&dir, "dir", "artifacts/batch", "directory for verified historical reports")
	}
	if args[0] != "migrate" {
		f.StringVar(&account, "account", "", "account ID (batch defaults to all accounts)")
		f.StringVar(&rulesPath, "rules", "etc/rules.json", "complete target rules file")
	}
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 || *timeout <= 0 || interval < 0 || (args[0] == "batch" && dir == "") {
		return fmt.Errorf("invalid arguments/timeout")
	}
	if args[0] == "batch" {
		if account == "" {
			supplied := false
			f.Visit(func(opt *flag.Flag) {
				if opt.Name == "account" {
					supplied = true
				}
			})
			if supplied {
				return fmt.Errorf("--account cannot be empty")
			}
		}
		return runBatch(ctx, account, rulesPath, dir, getenv("PNL_MYSQL_DSN"), *timeout, interval, out, stderr)
	}
	var rules pnl.Rules
	if args[0] != "migrate" {
		if account == "" {
			return fmt.Errorf("--account is required")
		}
		file, err := os.Open(rulesPath)
		if err != nil {
			return fmt.Errorf("cannot read rules file")
		}
		defer file.Close()
		b, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
		if err != nil || len(b) > 1<<20 {
			return fmt.Errorf("rules file exceeds 1 MiB or cannot be read")
		}
		rules, err = conf.ParseRules(b)
		if err != nil {
			return fmt.Errorf("invalid rules JSON or calculation rules")
		}
		if _, err := pnl.New(rules); err != nil {
			return fmt.Errorf("invalid calculation rules")
		}
	}
	dsn := getenv("PNL_MYSQL_DSN")
	if dsn == "" {
		return fmt.Errorf("PNL_MYSQL_DSN is required")
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	if args[0] == "migrate" {
		rules = pnl.DefaultRules()
	}
	p, cleanup, err := application.NewProvider(ctx, conf.Config{DSN: dsn, Rules: rules})
	if err != nil {
		return err
	}
	defer cleanup()
	if args[0] == "migrate" {
		if err := p.MaintenanceService.Migrate(ctx); err != nil {
			return fmt.Errorf("migration failed; check MySQL 8.4 and schema_migrations version/checksum/dirty state")
		}
		return json.NewEncoder(out).Encode(struct {
			SchemaVersion int `json:"schema_version"`
		}{4})
	}
	if args[0] == "verify-recovery" {
		r, err := p.MaintenanceService.VerifyRecovery(ctx, account)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(r)
	}
	r, err := p.MaintenanceService.RebuildProjection(ctx, account)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		Account          string `json:"account_id"`
		Version          uint64 `json:"data_version"`
		Rules            string `json:"rules_version"`
		RulesDigest      string `json:"rules_digest,omitempty"`
		AllocationPolicy string `json:"allocation_policy,omitempty"`
	}{account, r.DataVersion, r.RulesVersion, r.RulesDigest, r.AllocationPolicy})
}
