package httpx

import (
	"io"
	"mime"
	"net/http"
	"reflect"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
)

const BodyBytes int64 = 2 << 20

func invalid(field string) error { return errorx.New("INVALID_REQUEST", "INVALID_FORMAT", field, "") }

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if len(r.Header.Values("Content-Type")) != 1 || (r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity") {
		return nil, invalid("Content-Type/Content-Encoding")
	}
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return nil, invalid("Content-Type")
	}
	for key, value := range params {
		if key != "charset" || !strings.EqualFold(value, "utf-8") {
			return nil, invalid("Content-Type")
		}
	}
	if r.ContentLength > BodyBytes {
		return nil, errorx.New("BATCH_TOO_LARGE", "BODY_BYTES", "body", "")
	}
	r.Body = http.MaxBytesReader(w, r.Body, BodyBytes)
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		if _, ok := err.(*http.MaxBytesError); ok {
			return nil, errorx.New("BATCH_TOO_LARGE", "BODY_BYTES", "body", "")
		}
		return nil, invalid("body")
	}
	if err := jsonstrict.Validate(b, false); err != nil {
		return nil, invalid("body")
	}
	return b, nil
}

func BindAndValidate(c *app.RequestContext, message any) error {
	source, ok := c.Get("source_request")
	if !ok {
		return invalid("body")
	}
	r := source.(*http.Request)
	if r.Method == "GET" && (r.ContentLength != 0 || len(r.TransferEncoding) > 0) {
		return invalid("body")
	}
	var body []byte
	if r.Method == "POST" {
		w, _ := c.Get("source_writer")
		var err error
		body, err = readBody(w.(http.ResponseWriter), r)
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
		return errorx.New("INTERNAL_ERROR", "", "", "")
	}
	value = value.Elem()
	query, raw := value.FieldByName("RawQuery"), value.FieldByName("RawBody")
	if !query.CanSet() || query.Kind() != reflect.String || !raw.CanSet() || raw.Type() != reflect.TypeOf([]byte(nil)) {
		return errorx.New("INTERNAL_ERROR", "", "", "")
	}
	if account := value.FieldByName("AccountID"); account.IsValid() && account.Kind() == reflect.String {
		c.Set("account_id", account.String())
	}
	query.SetString(r.URL.RawQuery)
	raw.SetBytes(body)
	return nil
}
