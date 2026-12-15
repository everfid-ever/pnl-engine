# pnl-engine 开发入口

修改前阅读[全局工程规范](docs/Agents.md)、[技术方案](docs/technical-design.md)及[Zeng对齐决策](docs/zeng-alignment.md)；正式文档目录见[docs/README](docs/README.md)。

- 分层/装配以psych-core-api为主模板；IDL按业务拆分模型文件、统一pnl_api namespace，服务集中在api.thrift；根目录.hz，make update直接执行hz update。
- IDL → 生成DTO/Router → 薄Controller → Service → 按需Domain → Mapper。Service使用生成Req/Resp，Controller统一application.Get()和httpx.PostProcess；生产Provider/Wire装配，不引入镜像DTO或空转发层。
- DTO在所属用例/列表循环直接组装，保留共用显示处理；错误类型统一errorx，错误码/原因定义在types/errno，去除同字段错误包装。原始参数优先，严格输入校验不由框架强制转换替代。
- 金融v0.3、canonical-v1及001–004校验和保持；单币业务结果保持，多quote使用固定权重/schema2，规则变更须新版本和显式重建。完整精度状态与18位显示分开。
- 范围追加、历史尾部、可信恢复和稀疏查询按技术方案复用现有Engine/Domain/Mapper。查询仍全量内容校验，来源/完整金融差分由显式verify-recovery完成。
- M1/M2是里程碑，不是长期产品版本。现行默认zeng-pnl-v3，单币通过权重1/USDT换算1进入通用计算；state/checkpoint统一schema2，SQL publication统一format3。M1独立金融算例在仓库外的本地自测副本回归，旧配置/状态必须显式重建，不新增长期兼容分支，不自动清理开发数据。
- M2本地后端已验；incremental按IAppendRepository实际支持输出，SQL单/多币均true，纯参考仓储false。前端独立，M3/M4仍按原目标交付。
- docs随代码版本管理，只保留正式设计、规范、实施和验收文档。测试源码、样例和独立预期在仓库外维护，日志/运行JSON放忽略的artifacts/，不新增阶段报告或输出副本。
- 保留用户未提交工作，不自动commit；使用仓库外的测试副本执行适用自测，命令与产物规则见[验证与复现](docs/verification.md)。
