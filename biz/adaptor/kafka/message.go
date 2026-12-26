package kafka

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

const maxBodyBytes = 2 << 20

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$`)

// 消息头只负责传输身份和路由。正文沿用导入接口的原始 JSON，
// 保留数字文本和字段顺序，交给 Service 执行既有业务校验。
type message struct {
	source, id, kind string
}

func parse(record *kgo.Record) (message, error) {
	var msg message
	headers := make(map[string]string, 4)
	for _, header := range record.Headers {
		if !strings.HasPrefix(header.Key, "pnl-") {
			continue
		}
		switch header.Key {
		case "pnl-version", "pnl-source", "pnl-message-id", "pnl-kind":
		default:
			return msg, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "headers", "")
		}
		if _, exists := headers[header.Key]; exists || len(header.Value) > 96 {
			return msg, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, header.Key, "")
		}
		headers[header.Key] = string(header.Value)
	}
	if headers["pnl-version"] != "1" {
		return msg, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "pnl-version", "")
	}
	if source := headers["pnl-source"]; len(source) <= 64 && identifier.MatchString(source) {
		msg.source = source
	} else {
		return msg, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "pnl-source", "")
	}
	if id := headers["pnl-message-id"]; identifier.MatchString(id) {
		msg.id = id
	} else {
		return msg, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "pnl-message-id", "")
	}
	switch headers["pnl-kind"] {
	case "events", "prices":
		msg.kind = headers["pnl-kind"]
	default:
		return msg, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "pnl-kind", "")
	}

	if len(record.Value) > maxBodyBytes {
		return msg, errorx.New(errno.CodePayloadTooLarge, errno.ReasonBodyBytes, "body", "")
	}
	if err := jsonstrict.Validate(record.Value, false); err != nil {
		return msg, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "body", "")
	}
	// 分区键与业务账户必须一致，防止同一账户被不同分区并发处理。
	fields, err := jsonstrict.Object(record.Value, []string{"account_id", msg.kind}, []string{"account_id", msg.kind})
	if err != nil {
		return msg, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "body", "")
	}
	var account string
	if json.Unmarshal(fields["account_id"], &account) != nil || account == "" || account != string(record.Key) {
		return msg, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidAccountID, "account_id", "")
	}
	return msg, nil
}
