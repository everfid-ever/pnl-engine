package conf

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/authn"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
)

type Config struct {
	Address, DSN, Token             string
	Rules                           pnl.Rules
	RequestTimeout, ShutdownTimeout time.Duration
}

func Load(getenv func(string) string) (Config, error) {
	c := Config{Address: getenv("PNL_ADDR"), DSN: getenv("PNL_MYSQL_DSN"), Token: getenv("PNL_OPERATOR_TOKEN"), RequestTimeout: 30 * time.Second, ShutdownTimeout: 10 * time.Second}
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
	if !authn.ValidateToken(c.Token) {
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
	c.Rules, err = ParseRules(b)
	if err != nil {
		return c, fmt.Errorf("invalid rules JSON or calculation rules")
	}
	if _, err := pnl.New(c.Rules); err != nil {
		if errors.Is(err, pnl.ErrRulesNotImplemented) {
			return c, fmt.Errorf("configured calculation rules are not enabled in this build")
		}
		return c, fmt.Errorf("invalid calculation rules")
	}
	return c, nil
}

// ParseRules validates the rules contract without enabling a calculator or I/O.
// File-size limits remain the responsibility of the file-reading entry point.
func ParseRules(b []byte) (pnl.Rules, error) {
	var r pnl.Rules
	if err := jsonstrict.Decode(b, &r); err != nil {
		return r, err
	}
	fields, err := jsonstrict.Object(b, []string{"rules_version", "assets", "symbols", "price_max_age_seconds", "daily_price_max_age_seconds", "trade_allocation"}, nil)
	if err != nil {
		return r, err
	}
	if allocation, ok := fields["trade_allocation"]; ok {
		if _, err = jsonstrict.Object(allocation, []string{"policy", "weights_by_base"}, []string{"policy", "weights_by_base"}); err != nil {
			return r, err
		}
	}
	if err = pnl.ValidateRules(r); err != nil {
		return pnl.Rules{}, err
	}
	return r, nil
}
