package analysis

import (
	"net/url"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/internal"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

// date 只接受严格的 YYYY-MM-DD，防止 time.Parse 接受省略前导零等宽松写法。
func date(s, field string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil || t.Year() < 1000 || t.Format(time.DateOnly) != s {
		return time.Time{}, internal.Invalid(field)
	}
	return t, nil
}

// dateQuery 把可选的 from_date/to_date 原样交给领域层；
// 是否允许单边日期、缺省窗口如何取由领域查询规则决定。
func dateQuery(v url.Values) (portfolio.Query, error) {
	q := portfolio.Query{}
	if s, ok := v["from_date"]; ok {
		t, err := date(s[0], "from_date")
		if err != nil {
			return q, err
		}
		q.From = &t
	}
	if s, ok := v["to_date"]; ok {
		t, err := date(s[0], "to_date")
		if err != nil {
			return q, err
		}
		q.To = &t
	}
	return q, nil
}

// cutoff 解析持仓时点；缺省时由领域层使用请求捕获时钟作为截止点。
func cutoff(v url.Values) (*time.Time, error) {
	if s, ok := v["at"]; ok {
		t, err := internal.ParseTime(s[0], "at")
		return &t, err
	}
	return nil, nil
}
