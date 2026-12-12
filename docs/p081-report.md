# P08.1实现与验收报告

> 当前统一结论见[M2验收报告](m2-acceptance.md)：M2本地后端已验，incremental按v2规则/仓储能力声明；本页原有测量、false能力值及未完成描述保留对应历史范围，不能覆盖当前结论。查询全量内容校验与显式来源/金融审计的区别以统一报告为准。

日期：2026-12-12 · 范围：M2规则与接口契约 · 结论：本步骤完成，多计价币计算尚未启用

## 1. 交付与兼容

实现FIXED_WEIGHT_V1规则校验、完整规范规则digest/深拷贝、optional Thrift/DTO及schema2状态形状，详见[契约](m2-contract.md)。没有增加包级装配、Provider适配、空Domain或第二套计算器；现有Service/Domain/Mapper分工保持。

M1金融v0.3/zeng-pnl-v1、14 REST及query/body账户载体、字符串/null/空数组、CSV/canonical-v1、schema1/001及原限额保持。原规则、28组HTTP/5组CLI金样例、107接口场景文件、SQL/Compose/依赖及Wire生成图字节未变，SHA记录在[总证据](evidence/p081.json)。

配置解析成功不代表可以执行：HTTP启动、CLI replay、pnl-db rebuild都明确拒绝v2；rebuild在读取凭据/连接数据库前停止。multi_quote和incremental仍false，stage仍M1_P07。D05保持DESIGN_RESOLVED / IMPLEMENTATION_PENDING。

## 2. 新增测试

| 范围 | 验证 | 结果 |
|---|---|---|
| 规则 | 多symbol必须完整权重；未知/错base/缺项/负数/全0/越界/错策略/旧版本混用/不合法资产或精度；0搭配正数、最大权重和唯一币对默认值 | PASS |
| 严格JSON | 重复键、未知键、null、字符串、小数/指数权重及int64溢出拒绝 | PASS |
| digest | 独立规范字节及SHA；map顺序无关、默认1等价；权重/精度/年龄/版本变化不匹配；深拷贝不改原数据 | PASS |
| 入口门禁 | 合法v2仍无法调用M1计算器或启动/回放/重建，错误不泄露配置秘密 | PASS |
| HTTP/Thrift | 配置、ETH-BTC行、资产汇总、诊断缺价完整JSON；原生Thrift往返保留缺席与内部null区别 | PASS，序列化契约 |
| 状态 | schema2 JSON形状、80位精确字符串往返；M1写入不出现新增字段 | PASS，结构契约 |
| 真MySQL状态 | asset/trade schema2及schema1混入digest/policy/allocated_flows共6例，均在state metadata检查拒绝 | PASS |

新HTTP样例见[testdata/contract/p081.json](../testdata/contract/p081.json)，精确状态见[p081-state.json](../testdata/contract/p081-state.json)。HTTP测试的分析结果来自显式fixture替身；它不执行v2金融计算，也没有对合法多币种输入完成真实SQL发布。CheckRulesIdentity只验证调用者提供的身份，跨重启持久化绑定仍待P08.3。

## 3. 完整回归

```bash
make update
make wire
make check-generated
go test -race ./...
go vet ./...
go build ./cmd/...
# 以下使用本次专用MySQL，必须设置PNL_TEST_MYSQL_DSN
go test -race -tags=integration ./... -count=1 -timeout=180s
go test -tags=integration,performance ./tests/integration \
  -run 'Test(M1Performance|P081FullReplayBaseline)$' -count=1 -timeout=240s
```

上述检查通过。make update/wire原生执行，check-generated通过；M1的104业务场景及3个M3占位场景在内存+TCP、真实MySQL+TCP各107例，完整响应逐一匹配独立既有expected；每套包含40次后置检查，共417个实际HTTP请求。两套实际JSON摘要彼此一致，见[内存证据](evidence/p081-m1-memory.json)与[SQL证据](evidence/p081-m1-mysql.json)。旧金样例没有由实际输出重新生成。

## 4. 性能与负载

原M1预算不变且通过，本机Go1.25.5/darwin/arm64、非race测量：

| 历史物理事件数 | CSV/HTTP导入 | summary中位 | trade中位 | 完整参考 | 进程累计峰值RSS |
|---|---:|---:|---:|---:|---:|
| 1000 | 399.172ms | 8.841ms | 8.998ms | 2.378ms | 53.6MB |
| 10000 | 4112.431ms | 66.607ms | 68.178ms | 21.383ms | 72.6MB |

另冻结并执行纯M1全回放基线：1k/10k原历史、追加100条、中段事件revision2，独立现金预期分别3993/39993、4393/40393、3994/39994，资产与交易PNL均吻合。1k三个场景耗时2.298/2.374/1.989ms，10k为22.454/21.895/22.204ms。此处10100记录仅用于纯计算，未提高生产10000限额。

完整数据见[M1性能](evidence/p081-m1-performance.json)、[全回放基线](evidence/p081-full-replay-baseline.json)和[负载定义](../testdata/performance/p081-workloads.json)。实际读取记录/重算边界未插桩，保留null；没有增量/尾部重算测量。v2 quote价格更正/撤回已冻结场景，当前NOT_RUN，待P08.2；后续SQL耗时及扫描量预算已在优化前冻结于契约第6节。

## 5. Compose验证与构建限制

全新专用Compose项目/空数据卷，当前源码由Go1.25.5交叉编译CGO0 linux/arm64的三个命令通过：MySQL就绪、显式迁移、非root运行、CSV G样例PNL=9/version=2、重复不增版本、更正PNL=14/version=3、缺价null与日链接、重启恢复、rebuild保持输入版本、日志不含凭据。运行证据见[Compose结果](evidence/p081-compose.json)。只清理本次创建的环境。

**标准Dockerfile的全新构建未通过环境验证**：Docker Hub的golang:1.25.5-bookworm元数据请求连续两次超时。本次使用已缓存的先前应用运行镜像作为底层，覆盖当前三个可执行文件、config与CSV，通过临时Compose构建override完成运行验证。override不写入项目，原Dockerfile/Compose未改；此结果不能冒充标准Dockerfile从基础镜像完整构建成功。缓存镜像身份及范围见总证据，网络恢复后仍需补跑标准构建。

## 6. 下一步

按P08.2实现数量最小单位/价值残差分配、多quote换算、第三币/PT费用和逐symbol完整参考计算，以合法资金腿输入及D05手算结果验证。P08.3再完成schema2/002迁移、持久化指纹、显式rebuild及HTTP/CSV闭环，之后才开启multi_quote；检查点与增量仍属P09/P10。
