package httpx

import (
	"mime"
	"reflect"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

const (
	// BodyBytes 是业务请求体上限；Hertz 层预留更宽空间，让业务统一返回错误信封。
	BodyBytes           int64 = 2 << 20
	MaxRequestBodyBytes int64 = BodyBytes * 4
)

func invalid(field string) error {
	return errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, field, "")
}

func readBody(c *app.RequestContext) ([]byte, error) {
	contentTypes := c.Request.Header.PeekAll("Content-Type")
	encoding := string(c.Request.Header.Peek("Content-Encoding"))
	if len(contentTypes) != 1 || (encoding != "" && encoding != "identity") {
		return nil, invalid("Content-Type/Content-Encoding")
	}
	media, params, err := mime.ParseMediaType(string(contentTypes[0]))
	if err != nil || media != "application/json" {
		return nil, invalid("Content-Type")
	}
	for key, value := range params {
		if key != "charset" || !strings.EqualFold(value, "utf-8") {
			return nil, invalid("Content-Type")
		}
	}
	if c.Request.Header.ContentLength() > int(BodyBytes) {
		return nil, errorx.New(errno.CodePayloadTooLarge, errno.ReasonBodyBytes, "body", "")
	}
	body := c.Request.Body()
	if int64(len(body)) > BodyBytes {
		return nil, errorx.New(errno.CodePayloadTooLarge, errno.ReasonBodyBytes, "body", "")
	}
	if err := jsonstrict.Validate(body, false); err != nil {
		return nil, invalid("body")
	}
	return body, nil
}

func BindAndValidate(c *app.RequestContext, message any) error {
	if string(c.Request.Method()) == "GET" &&
		(len(c.Request.Body()) != 0 || len(c.Request.Header.Peek("Transfer-Encoding")) > 0) {
		return invalid("body")
	}
	var body []byte
	if string(c.Request.Method()) == "POST" {
		var err error
		body, err = readBody(c)
		if err != nil {
			return err
		}
		c.Request.SetBody(body)
	}
	// Hertz 负责类型绑定，同时保留原始输入。
	// 公开错误字段由 Service 的严格解析决定，不能被框架强制转换替代。
	_ = c.BindAndValidate(message)
	// 这些字段只是生成请求的运输元信息。
	// 反射仅在 HTTP 适配边界使用，不进入领域或金融结果转换。
	value := reflect.ValueOf(message)
	if value.Kind() != reflect.Pointer || value.IsNil() || value.Elem().Kind() != reflect.Struct {
		return errorx.New(errno.CodeInternalError, "", "", "")
	}
	value = value.Elem()
	query, raw := value.FieldByName("RawQuery"), value.FieldByName("RawBody")
	if !query.CanSet() || query.Kind() != reflect.String || !raw.CanSet() || raw.Type() != reflect.TypeOf([]byte(nil)) {
		return errorx.New(errno.CodeInternalError, "", "", "")
	}
	if account := value.FieldByName("AccountID"); account.IsValid() && account.Kind() == reflect.String {
		c.Set(ContextAccountID, account.String())
	}
	query.SetString(string(c.Request.URI().QueryString()))
	raw.SetBytes(body)
	return nil
}
