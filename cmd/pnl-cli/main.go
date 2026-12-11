package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"reflect"
	"syscall"

	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/provider"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := runContext(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	return runContext(context.Background(), args, stdout, stderr)
}
func runContext(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "import" {
		return runImport(ctx, args[1:], stdout, stderr, os.Getenv)
	}
	if len(args) > 0 && args[0] == "ready" {
		return runReady(ctx, args[1:], stdout, stderr)
	}
	if len(args) == 0 || args[0] != "replay" {
		return fmt.Errorf("usage: pnl-cli replay --input FILE [--rules FILE] [--at UTC] [--expect FILE] | import --kind events|prices --file FILE --account ID [--url ORIGIN] | ready [--url ORIGIN]")
	}
	f := flag.NewFlagSet("replay", flag.ContinueOnError)
	f.SetOutput(stderr)
	inputPath := f.String("input", "", "offline input JSON (required)")
	rulesPath := f.String("rules", "", "rules JSON; otherwise use built-in defaults")
	at := f.String("at", "", "override input valuation cutoff (UTC, at most microseconds)")
	expected := f.String("expect", "", "verify the explicitly supplied expected JSON fields")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 || *inputPath == "" {
		return fmt.Errorf("--input is required; positional arguments are not supported")
	}
	b, err := readFile(*inputPath)
	if err != nil {
		return err
	}
	input, err := parseInput(b)
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	if *at != "" {
		input.At, err = parseTime(*at)
		if err != nil {
			return err
		}
	}
	rules := pnl.DefaultRules()
	if *rulesPath != "" {
		b, err := readFile(*rulesPath)
		if err != nil {
			return err
		}
		rules = pnl.Rules{}
		rules, err = conf.ParseRules(b)
		if err != nil {
			return fmt.Errorf("invalid rules JSON or calculation rules")
		}
	}
	engine, err := provider.NewOfflineService(rules)
	if err != nil {
		return err
	}
	report, err := engine.Replay(input)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	output, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if *expected != "" {
		b, err := readFile(*expected)
		if err != nil {
			return err
		}
		if err := validateJSON(b, true); err != nil {
			return err
		}
		var want, got any
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		if err := d.Decode(&want); err != nil {
			return err
		}
		d = json.NewDecoder(bytes.NewReader(output))
		d.UseNumber()
		if err := d.Decode(&got); err != nil {
			return err
		}
		obj, ok := want.(map[string]any)
		if !ok || len(obj) == 0 {
			return fmt.Errorf("expected JSON must be a nonempty object")
		}
		if err := compareExpected(want, got, "$"); err != nil {
			return err
		}
		fmt.Fprintln(stderr, "verified expected fields")
	}
	_, err = fmt.Fprintln(stdout, string(output))
	return err
}

// Expected fixtures deliberately assert named fields, not every future field.
// Arrays still require equal length and order; omitted fields are not coverage.
func compareExpected(want, got any, path string) error {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: expected object", path)
		}
		for key, value := range w {
			actual, ok := g[key]
			if !ok {
				return fmt.Errorf("%s.%s: field missing", path, key)
			}
			if err := compareExpected(value, actual, path+"."+key); err != nil {
				return err
			}
		}
	case []any:
		g, ok := got.([]any)
		if !ok || len(w) != len(g) {
			return fmt.Errorf("%s: array length/type mismatch", path)
		}
		for i := range w {
			if err := compareExpected(w[i], g[i], fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	default:
		if !reflect.DeepEqual(want, got) {
			return fmt.Errorf("%s: expected %v, got %v", path, want, got)
		}
	}
	return nil
}
