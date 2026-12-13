package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/csvimport"
)

// runImport 把 CSV 流式提交到运行中的 HTTP 服务。
// 令牌只从环境读取；提交进度写入 stderr，最终汇总写入 stdout。
func runImport(ctx context.Context, args []string, out, stderr io.Writer, getenv func(string) string) error {
	f := flag.NewFlagSet("import", flag.ContinueOnError)
	f.SetOutput(stderr)
	kind := f.String("kind", "", "events or prices (required)")
	file := f.String("file", "", "UTF-8 CSV file (required)")
	account := f.String("account", "", "existing account ID (required)")
	endpoint := f.String("url", "http://127.0.0.1:8080", "HTTP origin; token from PNL_OPERATOR_TOKEN")
	timeout := f.Duration("timeout", 30*time.Second, "timeout per HTTP batch")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *file == "" || *account == "" || (*kind != "events" && *kind != "prices") {
		return fmt.Errorf("import requires --kind events|prices --file FILE --account ID")
	}
	input, err := os.Open(*file)
	if err != nil {
		return fmt.Errorf("cannot open CSV file")
	}
	defer input.Close()
	if info, err := input.Stat(); err != nil || info.Size() > csvimport.MaxFileBytes {
		return fmt.Errorf("cannot inspect CSV file or file exceeds 32MiB")
	}
	result, err := csvimport.Import(ctx, input, csvimport.Options{Kind: *kind, Account: *account, URL: *endpoint, Token: getenv("PNL_OPERATOR_TOKEN"), Timeout: *timeout}, stderr)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}

// runReady 查询 /readyz 并校验响应体；禁用重定向并限制响应大小，
// 只有状态码 200 且 body 明确为 ready 才视为就绪。
func runReady(ctx context.Context, args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("ready", flag.ContinueOnError)
	f.SetOutput(stderr)
	endpoint := f.String("url", "http://127.0.0.1:8080", "HTTP origin")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("ready does not accept positional arguments")
	}
	base, err := csvimport.ValidateURL(*endpoint)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, "GET", base+"/readyz", nil)
	if err != nil {
		return fmt.Errorf("invalid readiness request")
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("service is not ready")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return fmt.Errorf("service is not ready")
	}
	var result struct {
		Status string `json:"status"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&result) != nil || result.Status != "ready" {
		return fmt.Errorf("invalid readiness response")
	}
	_, err = fmt.Fprintln(out, `{"status":"ready"}`)
	return err
}
