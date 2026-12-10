package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/everfid-ever/pnl-engine/internal/httpapi"
	"github.com/everfid-ever/pnl-engine/internal/jsonstrict"
	"github.com/everfid-ever/pnl-engine/internal/pnl"
)

type config struct {
	Address, DSN, Token             string
	Rules                           pnl.Rules
	RequestTimeout, ShutdownTimeout time.Duration
}

func loadConfig(getenv func(string) string) (config, error) {
	c := config{Address: getenv("PNL_ADDR"), DSN: getenv("PNL_MYSQL_DSN"), Token: getenv("PNL_OPERATOR_TOKEN"), RequestTimeout: 30 * time.Second, ShutdownTimeout: 10 * time.Second}
	if c.Address == "" {
		c.Address = "127.0.0.1:8080"
	}
	_, port, err := net.SplitHostPort(c.Address)
	if err != nil {
		return c, fmt.Errorf("invalid PNL_ADDR")
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n > 65535 {
		return c, fmt.Errorf("invalid PNL_ADDR")
	}
	if c.DSN == "" {
		return c, fmt.Errorf("PNL_MYSQL_DSN is required")
	}
	if !httpapi.ValidateToken(c.Token) {
		return c, fmt.Errorf("PNL_OPERATOR_TOKEN must contain 32–256 Bearer token characters")
	}
	for name, target := range map[string]*time.Duration{"PNL_REQUEST_TIMEOUT": &c.RequestTimeout, "PNL_SHUTDOWN_TIMEOUT": &c.ShutdownTimeout} {
		if value := getenv(name); value != "" {
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 || d > 5*time.Minute {
				return c, fmt.Errorf("invalid %s (0 < duration <= 5m)", name)
			}
			*target = d
		}
	}
	file := getenv("PNL_RULES_FILE")
	if file == "" {
		file = "config/rules.json"
	}
	f, err := os.Open(file)
	if err != nil {
		return c, fmt.Errorf("cannot read PNL_RULES_FILE")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(b) > 1<<20 {
		return c, fmt.Errorf("rules file exceeds 1 MiB or cannot be read")
	}
	if err := jsonstrict.Decode(b, &c.Rules); err != nil {
		return c, fmt.Errorf("invalid rules JSON")
	}
	if _, err := pnl.New(c.Rules); err != nil {
		return c, fmt.Errorf("invalid calculation rules")
	}
	return c, nil
}
