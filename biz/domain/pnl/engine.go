package pnl

import (
	"regexp"
	"sort"
	"time"
)

// Engine 持有规范化规则和排序后的资产列表；除规则外不保存账户状态，
// 因此可被所有入口安全复用。
type Engine struct {
	rules  Rules
	assets []string
}

var eventSyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$`)

// New 校验并规范化规则，参考回放与持久化计算共用同一引擎。
func New(r Rules) (*Engine, error) {
	normalized, err := NormalizedRules(r)
	if err != nil {
		return nil, err
	}
	e := &Engine{rules: normalized}
	for asset := range normalized.Assets {
		e.assets = append(e.assets, asset)
	}
	sort.Strings(e.assets)
	return e, nil
}

// validTime 要求 UTC、年份有效、至多微秒精度且不晚于请求时钟；
// 持久化与跨系统比较都依赖这一不变式。
func validTime(t, now time.Time) bool {
	_, offset := t.Zone()
	return t.Year() >= 1000 && t.Year() <= 9999 && offset == 0 && t.Nanosecond()%1000 == 0 && !t.After(now)
}

// day 把所有时点归一到 UTC 日边界；逐日投影和检查点都以此为单位。
func day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
