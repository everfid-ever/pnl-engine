# pnl-engine 开发入口

分层与装配以 `psych-core-api/docs/Agents.md` 为主模板，IDL 使用 inno-agent 的业务拆分 Thrift 方式，具体规定见 [全局实现规范](docs/Agents.md)。修改前阅读 [重构计划](docs/refactoring-plan.md) 与 [Zeng对齐](docs/zeng-alignment.md)。

- 根目录 `.hz` 管理生成目录，`make update` 直接执行 `hz update`；生成说明与工具版本统一见 docs/Agents.md。
- IDL 按 account/config/ingest/analysis 拆为模型和 *_svc.thrift，api.thrift 只聚合；生成 DTO 同样分业务包。
- IDL → 生成 DTO/Router → Controller → Service → 按需 Domain → Mapper；生产统一 Provider/Wire。
- Controller及就绪检查统一使用无参数provider.Get()取得具体Service；Provider只在HTTP启动前Init一次，无请求级容器或聚合Services。Controller使用httpx.PostProcess；Service 直接使用生成 Req/Resp、字段注入和 Wire Set。不得新增镜像 DTO、手工生产装配图或空 Domain。
- M1金融v0.3、canonical-v1和001原DDL保持；部署新增002规则指纹迁移；HTTP v0.4采用业务/用例路径，无公共前缀，account_id只放GET query或POST body；D05完整回放/SQL/API/CSV已验，M2增量已验，M3–M4仍待完成；M2当前签收以docs/m2-acceptance.md为准，后续按总实现计划推进。
- DTO在所属Service直接组装，列表循环内填字段；不为一次性字段映射新增单项/列表转发方法。共享格式化规则保留，详见docs/Agents.md。
- 错误统一使用pkg/errorx，不保留同字段错误包装和Classification适配；查询直接读取生成请求字段或原始参数，禁止JSON/map/query往返，保留严格校验和参数来源优先级。
- 前端独立，本仓库保留 API、CSV 与 Compose；不自动提交。

多计价币持久化与接口闭环已完成，见docs/multi-quote-persistence.md。统一使用pnl.New，按规则生成schema1或schema2；新旧数据库均须显式migrate至004，旧账户空指纹须显式rebuild。指纹不匹配拒绝读取和导入，同版本不同内容拒绝重建；重建保留输入与data_version。multi_quote按规则启用，incremental按v2规则及范围增量仓储能力输出（M1/完整回放后端为false）。

多计价币检查点已实现，见docs/checkpoint-recovery.md：003派生表、同版本可信恢复与只读verify-recovery。M1/旧格式查询继续完整回放；新稀疏发布从最近状态恢复并逐日重估，保留原全量输入/结果摘要校验；多计价币普通追加写入已按docs/append-incremental.md范围读取和累计，incremental按v2规则及范围增量仓储能力输出（M1/完整回放后端为false）；M1不生成检查点。检查点schema1与projection schema2独立；坏点回退更早完整前缀/完整回放，原始输入损坏不得回退掩盖。

普通追加已接入现有portfolio/pnl/Mapper：004增加范围索引、发布格式与逐行摘要，checkpoint schema2保存可审计来源版本/重建基点。普通追加不全读旧输入或改写旧结果；历史修订/补录从安全点重算尾部，OPENING/起点变化或不可信点同锁完整回放；重复仍完整校验输入/结果内容且不写入。M1原全局哈希及完整响应保持。

历史更正已按docs/historical-tail.md接入既有Domain/Mapper。事件边界允许相等，价格必须严格前点；点后旧派生行删除/重算与输入同事务发布，点前结果字节/版本保持。001–004、IDL、HTTP/CSV和金融公式不变；稀疏查询已按docs/sparse-state-query.md实现，M2本地后端验收已通过。

多计价币完整发布使用既有004字段的projection_format=3表达稀疏结果；state_schema/checkpoint_schema仍2，无新增迁移。旧format2可继续读写，显式rebuild或合法完整发布才采用稀疏格式，重复不采用/修复。相同逻辑状态不重复写，边界日标签及重复估值issue时刻不作为状态变化。每日检查点保留。查询从最近数量状态接续原Engine期间回放，价格/日PNL/收益链接逐边界重新计算；原始输入/存储行仍全量校验，不宣称查询已避免全部历史SQL读取。

M2本地后端整体验收已完成，唯一当前结论见docs/m2-acceptance.md。SupportsIncremental只在v2规则且仓储实现IAppendRepository时为true；它是已验证写入能力声明，不是每个请求无全扫描的承诺。查询保留全量输入/结果内容摘要和版本边界校验；来源链重建与完整金融差分由显式verify-recovery完成。不得把verified=true单独解释为可信检查点恢复，须同时检查full_replay/rejected。M1能力声明和所有金额/null保持。
