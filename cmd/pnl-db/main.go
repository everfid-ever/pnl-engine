// pnl-db is explicit database maintenance; normal requests never migrate/rebuild.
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

	"github.com/everfid-ever/pnl-engine/internal/jsonstrict"
	"github.com/everfid-ever/pnl-engine/internal/pnl"
	"github.com/everfid-ever/pnl-engine/internal/service"
	"github.com/everfid-ever/pnl-engine/internal/store"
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
	if len(args) == 0 || (args[0] != "migrate" && args[0] != "rebuild") {
		return fmt.Errorf("usage: pnl-db migrate | rebuild --account ID [--rules FILE] [--timeout 2m]; DSN: PNL_MYSQL_DSN")
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(stderr)
	timeout := f.Duration("timeout", 2*time.Minute, "operation timeout")
	var account, rulesPath string
	if args[0] == "rebuild" {
		f.StringVar(&account, "account", "", "one account to rebuild (required)")
		f.StringVar(&rulesPath, "rules", "config/rules.json", "complete target rules file")
	}
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 || *timeout <= 0 {
		return fmt.Errorf("invalid arguments/timeout")
	}
	var rules pnl.Rules
	if args[0] == "rebuild" {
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
		if err := jsonstrict.Decode(b, &rules); err != nil {
			return fmt.Errorf("invalid rules JSON")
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
	s, err := store.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer s.Close()
	if args[0] == "migrate" {
		if err := s.Migrate(ctx); err != nil {
			return fmt.Errorf("migration failed; check MySQL 8.4 and schema_migrations version/checksum/dirty state")
		}
		return json.NewEncoder(out).Encode(struct {
			SchemaVersion int `json:"schema_version"`
		}{1})
	}
	a, err := service.New(s, rules, service.DefaultLimits(), time.Now)
	if err != nil {
		return fmt.Errorf("invalid service configuration")
	}
	r, err := a.RebuildProjection(ctx, account)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		Account string `json:"account_id"`
		Version uint64 `json:"data_version"`
		Rules   string `json:"rules_version"`
	}{account, r.DataVersion, r.RulesVersion})
}
