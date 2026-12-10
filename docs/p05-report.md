# P05实现报告与数据库运行

日期：2026-12-10 · 基线：v0.3 · rules_version：zeng-pnl-v1 · 阶段：M1/P05

工程结构已迁移为architecture-v2；下文保留该阶段业务证据，代码链接已映射到现位置。当前统一构造、DTO和接口规范见[Agents](Agents.md)，迁移证据见[重构报告](refactoring-report.md)。
本文保留P05阶段的历史范围和证据；当前P07与M1本地自动检查已完成，见[P07报告](p07-report.md)，下一步为P08关闭D05。
当前交付边界按用户要求调整：本仓库仅后端API、CSV与Compose，内置Web已移除；文中的早期Web计划属于历史范围，独立前端见[前端设计](frontend-design.md)。
## 1. 已完成范围

基于P04提交e1c4280，实现MySQL五张业务表的版本化迁移、Storage、原子发布、一致快照、完整精度状态和显式投影重建。新增维护命令pnl-db；未自动提交Git。

业务公式、canonical输入格式pnl-input-v1及六组金样例未改变。所有金融计算仍在pnl，Service编排；Store只处理映射、完整性、锁和SQL。没有ORM、通用事务框架或进程内正确性锁。

真实MySQL检查已执行。HTTP、认证、分页、Web/CSV入口尚未实现，因此只完成P05，没有完成M1或最终Zeng对齐。D05仍待M2关闭。

## 2. 实现位置与边界

| 位置 | 责任 |
|---|---|
| [store.go](../biz/infra/mapper/mysql/store.go) | 连接池、每连接UTC/严格模式、命名锁生命周期和瞬态错误分类 |
| [migrate.go](../biz/infra/mapper/mysql/migrate.go) / [001_init.sql](../biz/infra/mapper/mysql/migrations/001_init.sql) | 嵌入迁移、版本/checksum/dirty、数据库范围迁移锁 |
| [accounts.go](../biz/infra/mapper/mysql/accounts.go) | 创建/幂等、数据库账户上限锁、列表 |
| [input.go](../biz/infra/mapper/mysql/input.go) | 所有修订的JSON/Decimal/uint64行映射、追加写入 |
| [snapshot.go](../biz/infra/mapper/mysql/snapshot.go) | RR只读快照或锁定账户快照、输入计数/哈希验证 |
| [projection.go](../biz/infra/mapper/mysql/projection.go) | 两类结果替换、完整state、清单摘要与发布元数据 |
| [update.go](../biz/infra/mapper/mysql/update.go) | 输入+结果+版本同事务提交；维护时只替换投影 |
| [rebuild.go](../biz/domain/portfolio/rebuild.go) | 显式维护用例与消费方ProjectionStorage契约 |
| [pnl-db](../cmd/pnl-db/main.go) | 环境配置、迁移/单账户重建、超时和退出信号 |

依赖为cmd→Store/Service，Store→Service契约/pnl类型，Service→pnl。Store没有调用Engine、Project、Analyze或金额运算；没有SQL事务对象进入Service。

## 3. 数据库和迁移

目标为MySQL 8.4.x；本次使用8.4.7。直接依赖锁定go-sql-driver/mysql v1.10.1，间接依赖edwards25519 v1.2.0；原apd/v3 v3.2.3不变。

五张业务表仍为accounts/events/prices/asset_pnl/trade_pnl；另有一张运维表schema_migrations。accounts增加输入计数、projection_from/through、两类结果行数和BINARY(32)投影摘要。它们在发布事务内与结果一起更新，没有新增业务事实来源。

迁移001只初始化空数据库。已有完整001时校验版本、迁移文件SHA-256和非dirty状态；两进程同时迁移由数据库命名锁串行。非空未版本化数据库在写DDL前拒绝，不自动接管旧库。docs/schema.sql与嵌入迁移内容相同，实际执行以嵌入文件为准。

MySQL DDL会隐式提交，迁移先写dirty，全部DDL完成后才清除。真实DDL中途故障测试留下部分表和dirty，后续迁移明确拒绝；不假称DDL全回滚。初次部署遇dirty时，检查失败原因，换一个新建空库重新初始化；有业务数据的库须制定保留数据的修复迁移，不能直接清dirty或套用初始DDL。

每条物理连接使用UTC、parseTime、微秒时间、utf8mb4、STRICT_ALL_TABLES等严格模式；参数化SQL，关闭多语句和参数插值。普通读取显式使用RR只读事务，普通写入显式RR事务。连接池上限20、空闲10、最大寿命5分钟；默认连接超时5秒、读写超时30秒。维护命令总超时默认2分钟，可用--timeout调整。

## 4. 写入和一致读取

账户创建使用数据库范围命名锁，绑定固定连接，事务内处理同名重试、异名冲突和上限。普通导入只SELECT FOR UPDATE锁目标账户，不获取全局创建锁。释放命名锁失败时丢弃物理连接，避免把持锁连接放回池。

Update在账户锁下加载全部修订及投影清单，调用Service纯内存回调；有新增时追加输入、完整替换两类结果、更新账户版本/规则/清单，再提交。失败/取消全回滚；纯重复不重算、不改规则、不推进版本。M1完整替换的每行版本都等于账户发布版本，M2的保留旧行语义尚未实现。

Snapshot先读取账户发布元数据建立RR读视图，再读取输入和投影；提交读事务后交给Service计算查询结果。屏障测试在读到v2后让另一连接提交v3，继续读取仍全为v2，下一次才为v3。当前查询继续使用完整参考回放，没有把全扫描包装成增量或结果表查询优化。

所有输入记录校验计数、记录版本和已冻结的内容哈希。投影验证清单中的边界/计数，以及行/状态的规则、版本、精确数量和摘要；缺行、值被改或发布版本未就绪都返回不可用，不能伪装空账户。

投影摘要格式v1：先编码带Kind=projection-v1的From/Through头部，再编码按主键排序的asset-v1行及trade-v1行，以Go JSON Encoder的逐行紧凑JSON计算SHA-256。数值用完整字符串，JSON state先恢复固定类型，避免MySQL重排JSON键造成误判。它用于发现存储损坏，不取代输入哈希或数据库权限；调整摘要格式必须迁移或显式重建。

内部state使用完整Decimal字符串。asset_amount的DECIMAL(65,18)只保存精确余额数量；价格输入为DECIMAL(38,18)。估值/日金额用VARCHAR(128)，状态JSON不从展示量化值恢复。真实测试保存并读回1e-26非零市值；uint64最大sequence也无丢失。

## 5. 显式重建与规则维护

Service.RebuildProjection通过独立消费方ProjectionStorage契约调用Store。Store锁账户，读取并验证不可变输入，允许旧派生结果损坏；Service用目标Rules生成完整投影，Store在同一事务替换结果并发布规则。输入、内容哈希、接收时间和data_version均保持不变。即使投影全被删除，也可由同样输入恢复。

普通重复导入没有修复副作用。规则版本不匹配时查询和正常导入明确拒绝；维护完成后只有匹配目标规则的应用可读取该账户。规则内容改变必须使用新版本；部署时逐账户重建并检查，尚未完成的账户保持不就绪，不能只改版本字段。

重建仍检查原输入完整性、当前规则合法性和100000行可配置预算；坏输入不能靠重建掩盖。M1不自动按时间滚动投影，新增输入或显式重建才生成新UTC边界；查询仍从同快照输入回放。M2增量和M3调度留在对应阶段。

## 6. 运行命令

先自行创建专用空数据库，再通过环境变量提供DSN；程序不会读取.env，也不把DSN放进命令参数或输出。

```bash
export PNL_MYSQL_DSN='pnl:YOUR_PASSWORD@tcp(127.0.0.1:3306)/pnl_engine'
go run ./cmd/pnl-db migrate
go run ./cmd/pnl-db rebuild --account demo --rules config/rules.json
```

rebuild要求账户已经存在；P05没有对外创建/导入命令，生产入口留P06 HTTP和P07 CSV。migrate输出schema_version=1；rebuild输出account_id/data_version/rules_version。命令支持--timeout，错误非零退出，非法配置不输出凭据。

## 7. 验证与证据

环境：Go1.25.5/darwin/arm64；独立mysql:8.4.7容器，镜像摘要sha256:0426ec38c7a10aa45ba383887df7878f74ee70e2fd589c7b69207f3577901903。未接触已有业务数据库。集成测试只新建随机pnl_test_库，并仅删除自己创建成功的库；DSN中已有数据库名不被采用。

```bash
go fmt ./...
go test ./...
go test -race ./...
go vet ./...
go test -race -tags=integration ./biz/infra/mapper/mysql ./tests/integration -count=1 -v -timeout=120s
go vet -tags=integration ./biz/infra/mapper/mysql
go build ./cmd/...
go list -f '{{.ImportPath}}: {{join .Imports ", "}}' ./biz/domain/portfolio ./biz/infra/mapper/mysql
```

以上适用检查PASS。集成命令要求PNL_TEST_MYSQL_DSN，账户需有创建/删除新测试库的权限；缺配置明确输出BLOCKED并失败，不skip后报成功。默认go test不运行MySQL集成。构建二进制定向到工作目录，没有放进仓库。

| 验收范围 | 实际证据与边界 |
|---|---|
| Z18/Z19存储部分 | G重试、连续价格修订、旧修订不复活、冲突/跳号拒绝；保留全部历史 |
| Z20 | 在第二条输入、资产结果、交易结果、账户发布处用真实SQL触发器失败，输入/结果/版本回滚；测试驱动分别模拟提交前中断和真实COMMIT成功后丢失响应，稳定身份重试只生效一次 |
| Z21的M1 SQL部分 | 两独立连接池竞争同一下一修订，同内容一增一重、异内容一胜一冲突；持锁时另一账户可提交；大小写账户隔离；不代表M4双实例全部验收 |
| Z22 SQL部分 | 真实RR读视图跨并发提交、规则不就绪和重建后的版本匹配；HTTP翻页409/就绪检查未执行 |
| Z23 SQL部分 | 20并发创建跨池账户上限、满额同名重试、记录上限与纯重复；完整HTTP/负载部分未执行 |
| Z24/Z29存储部分 | 五业务表迁移、G=9/更正后14、两类state、1e-26完整精度、最大sequence、DSN截断参数覆盖与微秒身份保留、全VOID清空、缺失/修改结果拒绝、显式重建和规则切换 |
| M0/P04回归 | 原五组独立fixture、六组canonical金样例及Service行为继续通过 |

并发/故障钩子仅存在于integration测试文件：SQL触发器和驱动装饰器，没有生产故障接口。等待锁取消通过performance_schema实际观测InnoDB wait后再取消，不以固定sleep猜测锁顺序。DDL中断测试证明dirty保留，迁移并发也经过真实数据库。

额外重启检查实际停止并重启本次MySQL容器，重新装配进程连接后G仍为PNL=9、data_version=2；重复两条事件仍为duplicates=2。随后实际运行pnl-db migrate/rebuild，业务值和输入版本仍相同。测试重新读取Docker重启后的动态端口；样例库检查后已清理。此证据覆盖数据库重启，不等于M4备份恢复/多组件故障验收。

## 8. 下一步与限制

P06实现14个REST操作、认证、严格JSON、分页版本和健康/就绪协议，复用已有Service/Store。P07再接CSV/Web与M1性能和新环境复现。

当前只有初始迁移，尚无已有生产数据的升级迁移；正常查询/校验/写入仍完整扫描和重算。没有M2增量、M3消息/缓存/数仓/调度或M4最终负载/恢复证据。A05仅完成M1持久化部分，A06–A08和D05不据此关闭。
