# M0实现与阶段验证报告

日期：2026-12-10 · 需求/设计基线：v0.3 · rules_version：zeng-pnl-v1

工程结构已迁移为architecture-v1；下文保留该阶段业务证据，代码链接已映射到现位置。当前统一构造、DTO和接口规范见[Agents](Agents.md)，迁移证据见[重构报告](refactoring-report.md)。
本文保留本阶段的历史范围与检查；当前已完成P07与M1后端本地自动检查，见[P07报告](p07-report.md)，下一步为P08关闭D05。
当前交付边界按用户要求调整：本仓库仅后端API、CSV与Compose，内置Web已移除；文中的早期Web计划属于历史范围，独立前端见[前端设计](frontend-design.md)。
本文保留M0实施时的范围和证据，后续报告分别记录P04用例与P05存储。

## 1. 阶段结果

P00–P03已实现：Go工程、独立fixture、Decimal与领域类型、修订选择/顺序、真实余额、历史价格、账户/资产PNL、周期交易聚合、收益率、ROI、摊薄成本、BTC基准、占比和offline replay CLI。

业务基线对应[Zeng对齐决策](zeng-alignment.md)D01–D04/D06–D09；多计价币D05未关闭，M0构造函数明确只接收BASE/USDT规则，不自行分配多币对期初。

本阶段没有Service/Store、数据库、HTTP API、真实CSV导入或Web。输入为完整历史文件，核心只选择有效修订并回放，持久化修订/并发提交将在M1验证。没有伪造账户data_version。

## 2. 实现落点

| 位置 | 职责 |
|---|---|
| [decimal.go](../biz/domain/pnl/decimal.go) | 80位HalfEven，输入/输出边界、不可变Decimal与运算错误 |
| [rules.go](../biz/domain/pnl/rules.go)、[types.go](../biz/domain/pnl/types.go) | 只读规则、领域模型，区分实际quantity与统计holding |
| [input.go](../biz/domain/pnl/input.go) | 输入合法性、有效修订、顺序与as-of价格 |
| [balance.go](../biz/domain/pnl/balance.go) | 一次有序回放，实际余额、外部流和边界市值 |
| [analyze.go](../biz/domain/pnl/analyze.go)、[trade.go](../biz/domain/pnl/trade.go) | 两类PNL、日链接、ROI/摊薄、基准、占比及空值 |
| [pnl-cli](../cmd/pnl-cli/main.go) | 文件/JSON适配、规则加载、离线执行和独立预期校验 |
| [rules.json](../config/rules.json) | 默认规则样本；无Token/DSN |
| [fixture清单](../testdata/manifest.json) | 五组输入/独立expected及验收ID映射 |

纯计算不读文件、网络、数据库或当前时间；直接依赖仅标准库和apd，所有I/O归CLI。规则映射在构造时复制，输入/Decimal不被计算修改，并验证同一Engine和输入可并发读取。

## 3. 阶段验证

环境：Go1.25.5，darwin/arm64，apd/v3 v3.2.3；工程基于仓库提交03c118e，M0改动未自动提交。依赖锁在go.mod/go.sum。

| 检查 | 结果 | 范围 |
|---|---|---|
| go fmt ./... | PASS | 当前两个Go包 |
| go test ./... | PASS | 核心算例、输入边界、CLI和五组fixture |
| go test -race ./... | PASS | 含共享Engine/输入并发回放 |
| go vet ./... | PASS | 当前Go源码 |
| CLI构建与G/更正运行 | PASS | 可独立输出JSON、校验失败非零 |
| go list导入检查＋源码核对 | PASS | CLI→pnl；核心无外部I/O/自行取时钟 |

测试在同内容工作副本运行，写回仓库后复核；模块/构建缓存定向到本次工作目录。记录的PASS只覆盖现有代码，不延伸到未实现组件。

## 4. 主要行为证据

| 对应验收 | 已验证的M0范围 |
|---|---|
| Z02 | 加权/买卖交错；后买影响统计均价，closing−30/U60 |
| Z03 | 总费用独立扣减；closing7/U10/total17，G为−1/10/9 |
| Z04–Z06 | 转出进入统计卖出；期初申报/市值分开；只卖区间承接边界持仓 |
| Z07–Z11 | 单资产不扣J、资金流中性、无交易日、日/复合比率、零/未知、ROI/负摊薄/平仓null |
| Z12–Z13 | BTC100→120基准0.2且无需持BTC；占比0.3/0.7、零/未知权益 |
| Z15部分 | base/USDT费用、PT子集不重扣、实际数量与统计holding差异 |
| Z16–Z18部分 | 数字sequence、UTC等时边界、300/900秒、缺价、撤销不复活和完整历史修订 |
| Z24部分 | 字符串数值、拒绝科学计数、HalfEven、循环均价、极小数量、衍生大数和严格离线JSON |
| 经济不变量 | 5个固定随机种子×100次整数成交，用独立现金/币数量账本核对余额和总盈亏 |

G的独立expected还检查BTC资产PNL110、USDT−101、账户9及累计率9/101；更正后检查现金5/权益115、交易U15/total14/ROI14/95。expected只验证列出的字段，未列字段不算覆盖。

边界测试同时证明：价格可等于估值时点，事件恰好在at时不计数量；缺中间日价格时期间金额仍可知而累计收益率为null；成交gross数量未扣base费时，不能与真实quantity混用。

## 5. 最终验收状态与下一步

本报告是M0阶段记录，不将Z01–Z40全部标为PASS。来源覆盖的最终签收、MySQL事务、HTTP/CSV/Web、增量、实时、数仓、多来源/多实例、负载和恢复仍未验证。Z15第三币、D05及M2多币对尚未实施。

本报告形成时下一步为P04；现P04–P07已完成，下一步为P08关闭D05。现有纯计算器和fixture作为后续参考结果，不能在SQL、HTTP或Consumer里复制金融公式。
