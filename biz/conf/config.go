package conf

import (
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/authn"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
)

// Config 包含 HTTP 服务、MySQL、可选读模型、认证、金融规则和超时配置。
type Config struct {
	Address, DSN, Token                string
	RedisURL, ClickHouseURL            string
	ClickHouseUser, ClickHousePassword string
	Rules                              pnl.Rules
	WSOrigins                          []string
	RequestTimeout, ShutdownTimeout    time.Duration
}

// Load 从环境变量组装并校验启动配置。所有限制在启动时一次性检查，
// 运行期不再接受未经验证的默认值；规则文件必须能被当前引擎接受。
func Load(getenv func(string) string) (Config, error) {
	c := Config{Address: getenv("PNL_ADDR"), DSN: getenv("PNL_MYSQL_DSN"), Token: getenv("PNL_OPERATOR_TOKEN"), RequestTimeout: 30 * time.Second, ShutdownTimeout: 10 * time.Second}
	c.RedisURL = getenv("PNL_REDIS_URL")
	c.ClickHouseURL = getenv("PNL_CLICKHOUSE_URL")
	c.ClickHouseUser = getenv("PNL_CLICKHOUSE_USER")
	c.ClickHousePassword = getenv("PNL_CLICKHOUSE_PASSWORD")
	if c.ClickHouseUser == "" {
		c.ClickHouseUser = "pnl"
	}
	// 默认只监听回环地址，避免未配置时意外暴露到公网；端口必须可解析。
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
	if raw := getenv("PNL_WS_ORIGINS"); raw != "" {
		for _, entry := range strings.Split(raw, ",") {
			origin := strings.TrimSpace(entry)
			u, err := url.Parse(origin)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || origin != u.Scheme+"://"+u.Host {
				return c, fmt.Errorf("PNL_WS_ORIGINS requires exact HTTP or HTTPS origins")
			}
			c.WSOrigins = append(c.WSOrigins, origin)
		}
	}
	// 规则文件限制 1MiB，并同时通过严格 JSON 契约校验和 pnl.New 的规范化校验；
	// 两处都通过才说明该规则可作为本进程的运行身份。
	rules, err := LoadRules(getenv("PNL_RULES_FILE"))
	c.Rules = rules
	return c, err
}

// LoadRules 供 HTTP 和 Kafka 入口共用同一规则文件及校验边界。
func LoadRules(file string) (pnl.Rules, error) {
	if file == "" {
		file = "etc/rules.json"
	}
	f, err := os.Open(file)
	if err != nil {
		return pnl.Rules{}, fmt.Errorf("cannot read PNL_RULES_FILE")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(b) > 1<<20 {
		return pnl.Rules{}, fmt.Errorf("rules file exceeds 1 MiB or cannot be read")
	}
	rules, err := ParseRules(b)
	if err != nil {
		return pnl.Rules{}, fmt.Errorf("invalid rules JSON or calculation rules")
	}
	if _, err := pnl.New(rules); err != nil {
		return pnl.Rules{}, fmt.Errorf("invalid calculation rules")
	}
	return rules, nil
}

// ParseRules 只校验规则契约，不启动计算器或执行外部读写。
// 规则文件大小由读取文件的入口限制。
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
