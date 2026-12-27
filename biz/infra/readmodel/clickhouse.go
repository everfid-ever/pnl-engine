package readmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type record struct {
	SnapshotID string `json:"snapshot_id"`
	Ordinal    uint64 `json:"ordinal,string"`
	Header
	Row
}

// ClickHouse 的 HTTP 接口允许绑定查询参数，凭据只通过请求头传递。
func (m *Models) query(ctx context.Context, sql, id string, body io.Reader) (io.ReadCloser, error) {
	u := *m.clickhouse
	params := u.Query()
	params.Set("database", "pnl")
	params.Set("query", sql)
	params.Set("wait_end_of_query", "1")
	if id != "" {
		params.Set("param_id", id)
		// JSONEachRow 默认输出数字，显式引用 UInt64，避免版本号跨客户端丢失精度。
		params.Set("output_format_json_quote_64bit_integers", "1")
	}
	u.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-ClickHouse-User", m.user)
	req.Header.Set("X-ClickHouse-Key", m.password)
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("ClickHouse HTTP status %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// FINAL 合并重复补送。按序逐行比较发布头、物理行版本与精确状态，
// 缺行、多行、跨账户或跨规则的内容都使整份镜像失效。
func (m *Models) mirror(ctx context.Context, id string, image Image) []Row {
	const sql = `SELECT snapshot_id, ordinal, account_id, data_version, rules_version, rules_digest,
        publication_hash, through, kind, entity, as_of, row_version, payload
        FROM projection_rows FINAL WHERE snapshot_id = {id:String} ORDER BY ordinal FORMAT JSONEachRow`
	body, err := m.query(ctx, sql, id, nil)
	if err != nil {
		return nil
	}
	defer body.Close()
	dec := json.NewDecoder(body)
	rows := make([]Row, len(image.Rows))
	for i, expected := range image.Rows {
		var got record
		if err := dec.Decode(&got); err != nil || got != (record{id, uint64(i), image.Header, expected}) {
			return nil
		}
		rows[i] = got.Row
	}
	if dec.Decode(&record{}) != io.EOF {
		return nil
	}
	return rows
}

func (m *Models) insert(ctx context.Context, id string, image Image) bool {
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	for i, row := range image.Rows {
		if err := enc.Encode(record{id, uint64(i), image.Header, row}); err != nil {
			return false
		}
	}
	resp, err := m.query(ctx, "INSERT INTO projection_rows FORMAT JSONEachRow", "", &body)
	if err != nil {
		return false
	}
	defer resp.Close()
	n, err := io.Copy(io.Discard, resp)
	return err == nil && n == 0
}
