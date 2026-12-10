# 统一架构重构计划与目标目录

日期：2026-12-10 · 工程规范architecture-v1 · 金融/API基线v0.3不变

## 1. 目标与基线

按用户要求，以本地psych-core-api（参考HEAD 7251719）为唯一主模板。先更新Agents规范，再迁移当前实现，最后验证；不只移动目录后保留旧的构造、类型和输出边界。此前Service文件拆分的未提交修改已纳入本次工作树基线，保留全部现有测试和业务行为。

固定采用Provider集中装配、按用例组定义Application接口、显式DTO转换、领域消费持久化契约、Mapper事务和集中HTTP错误。保留标准库HTTP、SQL/Decimal及现有REST/CLI，不引入心理业务、Hertz/IDL或Wire。Wire停维的取舍在Agents统一记录，而不是各处自由选择。

## 2. 目标目录

```text
cmd/                         # pnl-engine / pnl-cli / pnl-db，进程入口
biz/
  adaptor/
    controller/pnlapi/       # accounts、config、inputs、history、analysis及协议边界
    router/                  # REST路由定义
    csvimport/               # CSV适配和HTTP客户端
  application/
    dto/                     # 显式输入/输出模型
    convert/                 # 独立显式DTO/领域转换
    service/                 # IAccount/IConfig/IIngest/IAnalysis/IMaintenance服务与实现
  domain/
    pnl/                     # 纯金融内核与既有独立算例
    portfolio/               # 账户/输入/快照/发布与查询领域及IPortfolioDomain
  infra/mapper/mysql/        # SQL模型、锁、事务、迁移、版本化状态与集成测试
  conf/                      # 环境和规则加载
pkg/
  jsonstrict/                # 共享JSON边界
  errorx/                    # 结构化业务错误
  authn/                     # Bearer字符语法
provider/                    # 唯一运行时构造图与清理
config/                      # 既有规则文件
scripts/                     # 本地配置及架构检查入口
testdata/                    # 六组canonical金样例、G和独立金融样例、CSV
architecture/                # 可执行分层/DTO/构造约束
```

Application接口以业务用例组定义，不为每个方法建空包；Controller只依赖Application/DTO。DTO不得别名或嵌入领域对象；Mapper的数据库行、领域模型及外部DTO分离。pnl内核保留聚合算法，portfolio将输入/版本编排与纯计算分开；未来业务域按相同模板扩展。

## 3. 分步实施

| 步骤 | 内容 | 验证门槛 |
|---|---|---|
| U01 规范和行为基线 | Agents/目标目录/计划；捕获当前工作树、CLI完整报告和HTTP成功/错误/缺价响应 | 保存原始测试、规则、schema、canonical和输出，先证明基线可运行 |
| U02 包迁移 | 旧pnl→domain/pnl，旧service→domain/portfolio，store→infra/mapper/mysql，httpapi→adaptor，jsonstrict→pkg | 编译和原测试持续可运行，无旧生产目录兼容壳 |
| U03 统一应用接口/DTO | IPortfolioDomain、五类应用服务；显式输入/输出转换；HTTP与CLI序列化DTO | 不直接返回领域结构；null/空数组、金额、字段/时点/版本行为与基线一致 |
| U04 Provider和入口 | 配置归conf，Provider构造Mapper/Domain/Application/API；cmd只管理进程与命令 | 不存在另一条生产装配路径；初始化失败清理、测试内存注入保持 |
| U05 目录与文档收敛 | 按操作组拆Controller，历史链接映射，更新技术方案/实施/验收/设计审查 | 主模板唯一、活动规范一致、无失效链接及旧目录 |
| U06 回归和安装 | Go单测/竞态/vet/build、架构约束、CLI/HTTP差分、真实MySQL集成和Compose | 金融/协议零未解释差异、真实组件验证、最终仓库与审查树字节一致 |

## 4. 行为冻结清单

不改变Zeng买入费用独立扣除、真实余额/统计holding、单资产不减J、日链接收益、UTC半开区间、价格年龄、Decimal80/HalfEven/显示18位、未知null和费用PT子集。不关闭D05，不新增M2–M4能力。

API路径/方法、Bearer、request_id、错误码/reason/field、401/404/503、健康、正文/批次/日期/分页限额、字符串数值与空数组保持。SQL迁移/状态schema/canonical字节和SHA-256金样例保持；全部CLI命令、flag、环境、stdout/stderr和Compose依赖/非root/数据卷保持。不得改金样例来适配错误重构。

## 5. 核验与完成记录

架构检查验证依赖方向、Controller不导入Domain/Mapper、DTO无领域字段/别名、Domain不反查Provider、cmd不自行构造依赖。差分忽略仅服务生成的request_id与创建时钟，不忽略任何金融值、版本、错误分类、数组顺序或null。

执行结果、已知差异和具体组件证据在重构报告中记录。未经执行的步骤不写PASS；U06完成前不把本计划视为已完成迁移。整体产品的独立前端和最终M2–M4验收不在本次结构迁移范围。

## 6. 本次执行状态

U01–U06已完成。实际目录、接口/DTO/Provider实现、28组API与五组完整CLI差分、架构约束、真实MySQL/Compose和性能证据见[重构报告](refactoring-report.md)。原金融/API基线不变，M2–M4和独立前端未实施。
