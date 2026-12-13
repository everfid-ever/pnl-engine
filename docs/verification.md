# 验证与复现

文档保留验收结论、范围和关键指标；固定输入、独立预期与完整接口契约放在[testdata](../testdata)。运行日志、响应副本和性能JSON写入`artifacts/`，该目录由Git和Docker构建上下文忽略；CI可将其作为构建产物上传，不提交回仓库。以下命令在仓库根目录执行。

## 常规检查

```bash
mkdir -p artifacts
make update
make wire
make check-generated
PNL_M1_API_REPORT="$PWD/artifacts/m1-memory.json" go test -race ./...
go vet ./...
go build ./cmd/...
```

D05独立算例位于[testdata/multi-quote/d05-allocation-cases.json](../testdata/multi-quote/d05-allocation-cases.json)。[M1契约](../testdata/contract/m1)与[v2契约](../testdata/contract/multi-quote.json)包含完整请求和预期响应（config明确区分内存response与SQL response_mysql），测试只比较预期，不用运行输出覆盖golden。生成工具版本见[Agents](Agents.md)。

## MySQL与性能

提供专用MySQL的`PNL_TEST_MYSQL_DSN`，测试账号需要创建/删除随机测试库的权限；不要指向开发业务库。没有DSN时集成测试会明确失败。

```bash
mkdir -p artifacts
PNL_M1_API_REPORT="$PWD/artifacts/m1-mysql.json" \
PNL_MULTI_QUOTE_API_REPORT="$PWD/artifacts/multi-quote-mysql.json" \
go test -race -tags=integration ./biz/infra/mapper/mysql ./tests/integration \
  -count=1 -json -timeout=300s > artifacts/integration.jsonl

PNL_PERF_REPORT="$PWD/artifacts/performance-m1.json" \
PNL_MULTI_QUOTE_PERF_REPORT="$PWD/artifacts/performance-reference.json" \
PNL_MULTI_QUOTE_PERSISTENCE_PERF_REPORT="$PWD/artifacts/performance-multi-quote.json" \
PNL_APPEND_PERF_REPORT="$PWD/artifacts/performance-append.json" \
PNL_TAIL_HTTP_PERF_REPORT="$PWD/artifacts/performance-tail-http.json" \
PNL_SPARSE_PERF_REPORT="$PWD/artifacts/performance-sparse.json" \
go test -tags=integration,performance ./tests/integration \
  -run Performance -count=1 -timeout=300s

PNL_TAIL_PERF_REPORT="$PWD/artifacts/performance-tail-sql.json" \
go test -tags=integration,performance ./biz/infra/mapper/mysql \
  -run TestHistoricalTailPerformance -count=1 -timeout=300s
```

冻结的1k/10k场景、追加100条及中段修订三次中位预算见[负载清单](../testdata/performance/p081-workloads.json)，它定义场景和门槛，不是当前运行结果。上述测试保留真实事务、范围计数、完整参考差分和原有时间/RSS预算；本机结果不代表生产并发SLO。标准镜像、CSV和维护命令的运行步骤见[README](../README.md)，多计价币规则切换见[技术方案](technical-design.md)。

## 历史记录

原始运行产物在清理前提交`516d88b`中保留，可按具体文件查询，例如：

```bash
mkdir -p artifacts
git show 516d88b:docs/evidence/m2-checks.json > artifacts/historical-m2-checks.json
```

这是历史结果，不代表当前工作树重新验证。当前M2签收范围、查询校验边界和未完成项见[M2统一验收报告](m2-acceptance.md)。阶段过程稿与原始输出均可从上述Git版本查询；后续只维护正式文档及相关验收总结，不新增过程报告或输出副本。
