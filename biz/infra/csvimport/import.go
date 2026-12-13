// Package csvimport 将有序 CSV 记录适配到现有 HTTP 接口。
// 本包不直连数据库，也不计算金融指标。
package csvimport

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
)

const MaxFileBytes int64 = 32 << 20
const maxBodyBytes = 2 << 20

// Options 描述一次 CSV 导入的目标账户、记录类型和 HTTP 连接参数。
type Options struct {
	Kind, Account, URL, Token string
	Timeout                   time.Duration
}

// Summary 汇总已确认提交的批次数、记录数和最终数据版本。
type Summary struct {
	RulesDigest      string `json:"rules_digest,omitempty"`
	AllocationPolicy string `json:"allocation_policy,omitempty"`
	Account          string `json:"account_id"`
	Kind             string `json:"kind"`
	Records          int    `json:"records"`
	Batches          int    `json:"batches"`
	Added            int    `json:"added"`
	Duplicates       int    `json:"duplicates"`
	Version          string `json:"data_version,omitempty"`
	Rules            string `json:"rules_version,omitempty"`
}

// ImportError 同时携带物理行号、已确认行数和失败批次，
// 使流式导入失败后仍能准确判断哪些记录已提交。
type ImportError struct {
	Line, First, Last, Committed int
	Code, Reason, RequestID      string
	Unknown                      bool
}

func (e *ImportError) Error() string {
	where := "input before the next complete record"
	if e.First > 0 && e.Last >= e.First {
		where = fmt.Sprintf("batch at physical lines %d–%d", e.First, e.Last)
	} else if e.First > 0 {
		where = fmt.Sprintf("unsubmitted batch starting at physical line %d", e.First)
	}
	if e.Line > 0 {
		where = fmt.Sprintf("record at physical line %d (batch %d–%d)", e.Line, e.First, e.Last)
	}
	message := fmt.Sprintf("CSV %s: %s/%s; %d records confirmed in earlier batches", where, e.Code, e.Reason, e.Committed)
	if e.RequestID != "" {
		message += "; request_id=" + e.RequestID
	}
	if e.Unknown {
		message += "; last batch outcome is unknown, retry with original identities"
	}
	return message
}

type record struct {
	JSON json.RawMessage
	ID   string
	Line int
}
type batchProgress struct {
	RulesDigest      string `json:"rules_digest,omitempty"`
	AllocationPolicy string `json:"allocation_policy,omitempty"`
	Batch            int    `json:"batch"`
	First            int    `json:"first_line"`
	Last             int    `json:"last_line"`
	Added            int    `json:"added"`
	Duplicates       int    `json:"duplicates"`
	Version          string `json:"data_version"`
}

var eventID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$`)
var assetID = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}$`)
var accountID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var digits = regexp.MustCompile(`^[0-9]+$`)
var utcStamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,6})?Z$`)

// stamp 只接受带 Z 的 UTC 时间且精度不超过微秒，与服务端规范化口径一致。
func stamp(s string) (string, error) {
	if !utcStamp.MatchString(s) {
		return "", errors.New("UTC_TIME")
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Year() < 1000 {
		return "", errors.New("UTC_TIME")
	}
	return t.UTC().Format(time.RFC3339Nano), nil
}

// integer 只接受无符号十进制串；revision/sequence 不允许 0。
func integer(s string, bits int) (uint64, error) {
	if !digits.MatchString(s) {
		return 0, errors.New("UNSIGNED_INTEGER")
	}
	v, err := strconv.ParseUint(s, 10, bits)
	if err != nil || v == 0 {
		return 0, errors.New("UNSIGNED_INTEGER")
	}
	return v, nil
}

// header 要求表头精确覆盖预期列（顺序可不同）；缺失、多余或重复列都会拒绝，
// 避免列错位被静默解释成另一种业务字段。
func header(fields []string, kind string) (map[string]int, error) {
	names := strings.Split("event_id,revision,type,occurred_at,sequence,payload", ",")
	if kind == "prices" {
		names = strings.Split("asset,observed_at,revision,voided,price_usdt", ",")
	}
	if len(fields) != len(names) {
		return nil, errors.New("HEADER_COLUMNS")
	}
	allowed := make(map[string]bool)
	for _, name := range names {
		allowed[name] = true
	}
	index := make(map[string]int)
	for i, name := range fields {
		if !allowed[name] {
			return nil, errors.New("HEADER_COLUMNS")
		}
		if _, exists := index[name]; exists {
			return nil, errors.New("DUPLICATE_HEADER")
		}
		index[name] = i
	}
	return index, nil
}

// identity 是批内去重键：事件用 event_id，价格用 asset/observed_at。
func identity(row []string, index map[string]int, kind string) (string, error) {
	if kind == "events" {
		id := row[index["event_id"]]
		if !eventID.MatchString(id) {
			return "", errors.New("EVENT_ID")
		}
		return id, nil
	}
	asset := row[index["asset"]]
	if !assetID.MatchString(asset) {
		return "", errors.New("ASSET")
	}
	at, err := stamp(row[index["observed_at"]])
	return asset + "/" + at, err
}

// encode 把一行 CSV 转成服务端请求载荷。VOID 事件必须没有时点/序号/载荷；
// 价格作废修订必须没有价格值，非作废修订必须有价格值。
func encode(row []string, index map[string]int, kind string) (json.RawMessage, error) {
	value := func(name string) string { return row[index[name]] }
	revision, err := integer(value("revision"), 32)
	if err != nil {
		return nil, errors.New("REVISION")
	}
	m := map[string]any{"revision": uint32(revision)}
	if kind == "events" {
		m["event_id"], m["type"] = value("event_id"), value("type")
		if value("type") == "VOID" {
			if value("occurred_at") != "" || value("sequence") != "" || value("payload") != "" {
				return nil, errors.New("VOID_FIELDS")
			}
		} else {
			at, err := stamp(value("occurred_at"))
			if err != nil {
				return nil, err
			}
			sequence, err := integer(value("sequence"), 64)
			if err != nil {
				return nil, errors.New("SEQUENCE")
			}
			payload := []byte(value("payload"))
			if err := jsonstrict.Validate(payload, false); err != nil {
				return nil, errors.New("PAYLOAD_JSON")
			}
			var object map[string]json.RawMessage
			if json.Unmarshal(payload, &object) != nil || object == nil {
				return nil, errors.New("PAYLOAD_OBJECT")
			}
			m["occurred_at"], m["sequence"], m["payload"] = at, strconv.FormatUint(sequence, 10), json.RawMessage(payload)
		}
	} else {
		at, err := stamp(value("observed_at"))
		if err != nil {
			return nil, err
		}
		m["asset"], m["observed_at"] = value("asset"), at
		voided := value("voided")
		if voided != "" && voided != "false" && voided != "true" {
			return nil, errors.New("VOIDED_BOOLEAN")
		}
		if voided == "true" {
			if value("price_usdt") != "" {
				return nil, errors.New("VOID_PRICE")
			}
			m["voided"] = true
		} else {
			if value("price_usdt") == "" {
				return nil, errors.New("PRICE_REQUIRED")
			}
			m["price_usdt"] = value("price_usdt")
		}
	}
	return json.Marshal(m)
}

// Import 流式读取不超过 32MiB 的文件，内存中只缓存一批记录。
// 未提交的失败批次会丢弃，已确认的批次保留；不自动重排或重试。
func Import(ctx context.Context, input io.Reader, options Options, progress io.Writer) (Summary, error) {
	result := Summary{Account: options.Account, Kind: options.Kind}
	client, err := newClient(options)
	if err != nil {
		return result, err
	}
	if progress == nil {
		progress = io.Discard
	}
	// 文件级 UTF-8 BOM 在此容忍；后续任何单元格再出现 BOM 都视为格式错误。
	source := bufio.NewReader(&sizeGuard{source: input, left: MaxFileBytes})
	if b, _ := source.Peek(3); string(b) == "\xef\xbb\xbf" {
		_, _ = source.Discard(3)
	}
	// FieldsPerRecord=-1 允许先自行校验列数，以便返回精确行号；表头仍需完全匹配。
	reader := csv.NewReader(source)
	reader.FieldsPerRecord = -1
	fields, err := reader.Read()
	if err != nil {
		line, reason := 0, "CSV_HEADER"
		if err == io.EOF {
			line, reason = 1, "HEADER_REQUIRED"
		}
		var parse *csv.ParseError
		if errors.As(err, &parse) {
			line = parse.StartLine
		}
		return result, &ImportError{Line: line, First: line, Last: line, Code: "CSV_FORMAT", Reason: reason}
	}
	line, _ := reader.FieldPos(0)
	index, err := header(fields, options.Kind)
	if err != nil {
		return result, &ImportError{Line: line, First: line, Last: line, Code: "CSV_FORMAT", Reason: err.Error()}
	}
	batch := []record{}
	seen := make(map[string]bool)
	emptyBody, _ := client.body([]json.RawMessage{})
	overhead := len(emptyBody)
	bodySize := overhead
	// flush 是提交边界：成功后才推进已确认计数并输出进度；
	// 失败批次不重试、不重排，Committed 保留此前已确认的行数。
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		summary, err := client.send(ctx, batch)
		if err != nil {
			e := err.(*ImportError)
			e.Committed = result.Records
			return e
		}
		result.Records += len(batch)
		result.Batches++
		result.Added += summary.Added
		result.Duplicates += summary.Duplicates
		result.Version, result.Rules = summary.Version, summary.Rules
		result.RulesDigest, result.AllocationPolicy = summary.RulesDigest, summary.AllocationPolicy
		_ = json.NewEncoder(progress).Encode(batchProgress{Batch: result.Batches, First: batch[0].Line, Last: batch[len(batch)-1].Line, Added: summary.Added, Duplicates: summary.Duplicates, Version: summary.Version, RulesDigest: summary.RulesDigest, AllocationPolicy: summary.AllocationPolicy})
		batch = nil
		seen = make(map[string]bool)
		bodySize = overhead
		return nil
	}
	limit := 500
	if options.Kind == "prices" {
		limit = 1000
	}
	localError := func(line int, reason string) error {
		first := line
		if len(batch) > 0 {
			first = batch[0].Line
		}
		return &ImportError{Line: line, First: first, Last: line, Committed: result.Records, Code: "CSV_FORMAT", Reason: reason}
	}
	// 流式逐行处理，内存中只保留当前批；批满、同一身份再次出现或
	// 请求体接近上限时提交，不做全文件预读。
	for {
		if err := ctx.Err(); err != nil {
			return result, localError(0, "CANCELLED")
		}
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			line := 0
			var parse *csv.ParseError
			if errors.As(err, &parse) {
				line = parse.StartLine
			}
			return result, localError(line, "CSV_RECORD")
		}
		line, _ := reader.FieldPos(0)
		// 列数和 UTF-8 是本地可判定的错误，直接失败，不发送请求。
		if len(row) != len(index) {
			return result, localError(line, "COLUMN_COUNT")
		}
		for _, value := range row {
			if !utf8.ValidString(value) || strings.ContainsRune(value, '\ufeff') {
				return result, localError(line, "UTF8_OR_BOM")
			}
		}
		id, err := identity(row, index, options.Kind)
		if err != nil {
			return result, localError(line, err.Error())
		}
		// 同一批里同一身份只能出现一次，否则无法确定两个修订的提交顺序；
		// 先提交当前批，让下一次出现从新的批次开始。
		if seen[id] {
			if err := flush(); err != nil {
				return result, err
			}
		}
		b, err := encode(row, index, options.Kind)
		if err != nil {
			return result, localError(line, err.Error())
		}
		// 按实际编码后的请求体大小切批，避免固定条数在长载荷下超限。
		need := len(b)
		if len(batch) > 0 {
			need++
		}
		if bodySize+need > maxBodyBytes {
			if err := flush(); err != nil {
				return result, err
			}
			need = len(b)
		}
		if bodySize+need > maxBodyBytes {
			return result, localError(line, "ROW_EXCEEDS_BODY_LIMIT")
		}
		batch = append(batch, record{b, id, line})
		seen[id] = true
		bodySize += need
		if len(batch) == limit {
			if err := flush(); err != nil {
				return result, err
			}
		}
	}
	// 提交最后一批有效记录。
	if err := flush(); err != nil {
		return result, err
	}
	return result, nil
}

// sizeGuard 在读取层硬性限制文件总字节数；即使调用方传入无限流也不会无界读取。
type sizeGuard struct {
	source io.Reader
	left   int64
}

func (r *sizeGuard) Read(b []byte) (int, error) {
	if r.left == 0 {
		var extra [1]byte
		n, err := r.source.Read(extra[:])
		if n > 0 {
			return 0, errors.New("CSV exceeds 32MiB")
		}
		return 0, err
	}
	if int64(len(b)) > r.left {
		b = b[:int(r.left)]
	}
	n, err := r.source.Read(b)
	r.left -= int64(n)
	return n, err
}
