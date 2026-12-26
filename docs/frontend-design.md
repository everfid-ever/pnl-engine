# pnl-engine 独立前端设计

日期：2026-12-12 · 对接API：v0.5 · 状态：正式设计，独立前端尚未实现

## 1. 交付边界与目标

前端由用户在独立仓库开发和部署，仓库名暂用pnl-admin，不在pnl-engine重新增加web/、静态页面或Node构建。pnl-engine继续提供Go计算、Service/MySQL、REST、CSV、Compose，以及 WebSocket 通知。现有后端Compose只启动MySQL、迁移和Go服务，不增加前端容器。

本设计参考本地psych-admin当前工作树，HEAD为ab5b523。参考的是实际代码结构和开发方式，未改动psych-admin，也不复制其用户/组织/角色业务。API字段、空值、错误、金融口径以[接口文档](api.md)和[需求](requirements.md)为权威；本文定义客户端如何使用它们。整体交付边界见[决策D10](zeng-alignment.md)。

首版目标是完整展示已导入数据的两种PNL、收益率、费用、ROI、摊薄成本、实际持仓、BTC基准、占比和事件修订历史。首版采用手动刷新；按config声明展示多计价币等实际后端能力，不额外承诺来源历史完整或实时行情已接入。CSV导入继续使用后端CLI，首版页面不再实现一套CSV解析、拆批和修订引擎。

## 2. psych-admin参考映射

以下路径均相对psych-admin仓库；是本次实际检查的位置，不是拟建的目录。

| 参考位置 | 实际组织方式 | 独立前端采用方式 |
|---|---|---|
| package.json、vite.config.ts | React/TypeScript/Vite、pnpm；Tailwind，TanStack文件路由 | 沿用技术路线，独立package.json和锁文件，不复制整份依赖 |
| src/main.tsx、routes/__root.tsx | 入口装配Router/QueryProvider，根路由提供主题、通知和Outlet | 入口统一装配，开发工具仅开发环境加载 |
| routes/_authenticated/route.tsx | 路由守卫、侧栏、DashboardLayout、Outlet | 建立连接后的布局；单操作员，无角色权限树 |
| routes/_authenticated/admin/panel/index.tsx | 路由持有筛选并调用useQuery、组合看板 | 页面只组合筛选、查询和展示，不承担金融计算 |
| routes下components/layouts/data | 页面私有组件、布局和列定义就近放置 | 采用同样就近原则，不把所有业务塞进公共components |
| src/apis/*/index.ts | 按业务拆分请求函数 | 按accounts/config/analysis/events拆分，保留响应meta |
| src/lib/request.ts | Axios创建、认证、响应/错误、可选Zod校验 | 使用PNL信封和Bearer，保留错误code/details/request_id |
| integrations/tanstack-query/root-provider.tsx | 一个QueryClient；参考项目配置retry=0及keepPreviousData | 保留单实例；PNL整组快照不使用keepPreviousData跨筛选占位 |
| components/ui、common、layouts | UI基础件、可复用展示件、布局 | 沿用分工，PNL财务语义放业务目录 |
| store/user.ts、lib/utils.ts | Zustand保存用户，Token与用户信息持久化 | 仅借鉴轻量store方式；PNL Token只在内存，无用户信息接口 |
| styles/index.css、theme.css；env.ts | 样式入口、主题和环境校验 | 保留公开地址/标题配置；任何VITE_*中都不放Token或数据库凭据 |

需要适配的差异：psych-admin使用code/msg/data信封、Authorization直接装载Token、本地存储Token及角色守卫；PNL使用data/meta成功信封、HTTP错误信封和Authorization: Bearer TOKEN。不能直接复制其request封装后丢弃meta，不能照搬登录/刷新Token/用户资料/角色接口。也不引入window.setBase等可在运行中改变认证目标的全局入口。

建议首版依赖按上述已有方案选取：React、TypeScript、Vite、TanStack Router/Query/Table、Axios、Zod、Tailwind与Radix组件、Zustand、Recharts；测试沿用Vitest/Testing Library，浏览器验收可在前端项目增加Playwright。仅安装已被实际页面使用的包；不复制AI、词云、文档导出或多套日期库。具体版本在创建前端项目时验证兼容并锁定，本文不把参考仓库的latest范围当作版本锁定。

## 3. 项目结构与依赖

```text
pnl-admin/
  src/
    main.tsx
    env.ts
    routeTree.gen.ts                 # 路由插件生成，不手工维护
    routes/
      __root.tsx
      (auth)/connect.tsx
      _authenticated/
        route.tsx                   # 守卫与布局
        index.tsx                   # 跳转账户列表
        accounts/
          index.tsx                 # 列表与创建账户
          components/create-account-dialog.tsx
          $accountId/
            route.tsx               # 账户标题、查询上下文与子路由
            overview/index.tsx
            overview/components/    # 本页卡片和图表
            trades/index.tsx
            trades/components/
            trades/data/columns.tsx
            positions/index.tsx
            daily/index.tsx
            events/index.tsx
            events/data/columns.tsx
      _errors/404.tsx
      _errors/500.tsx
    apis/
      common/types.ts               # 信封、Meta、ApiError、DecimalString
      common/schema.ts              # 共用运行时协议校验
      accounts/index.ts
      config/index.ts
      analysis/index.ts             # 各金融查询的薄请求函数
      analysis/snapshot.ts          # 整组版本/边界校验与有界重试
      events/index.ts
    components/
      ui/                           # Button、Table、Dialog等基础件
      layouts/                      # Sidebar、Header、DashboardLayout
      common/                       # 复用筛选、状态、Issues、版本说明
    hooks/                          # 多页真实复用的查询/交互Hook
    lib/
      request.ts                    # HTTP与结构化错误，支持AbortSignal
      format.ts                     # 纯展示格式，保留原始字符串
      router-guards.ts
    store/session.ts                # 内存Token和会话代号
    integrations/tanstack-query/root-provider.tsx
    styles/index.css
    styles/theme.css
  vite.config.ts
  package.json
  pnpm-lock.yaml
```

页面依赖apis和组件；apis依赖request及DTO；基础UI不依赖路由、API或session。store不保存第二份服务器结果，Query持有快照；路由搜索参数保存筛选。单页状态用本地state；只在跨页面确有消费者时提升到hooks/common。不上前端Repository/Service/Manager层，不为每个组件增加接口。

复用psych-admin的路由插件忽略components/layouts/data目录配置，避免列定义和私有组件被识别成路由。先用@/一个src别名；不提前为每个页面建立一组别名。

## 4. 路由、页面与接口

路由中的_authenticated是无路径布局；用户实际URL不包含它。认证页表示连接操作员Token，不冒充后端提供用户名密码登录。

| URL | 内容 | 后端接口 |
|---|---|---|
| /connect | 输入Token、验证连接、明确清除会话 | GET /config/get |
| /accounts | 账户列表、创建、选择账户 | GET /account/list、POST /account/create |
| /accounts/$accountId/overview | 两种PNL分别展示、期初/期末权益、外部流、日与累计率、BTC基准、占比 | /analysis/asset_summary、asset_daily、trade_pnl、balances、asset_allocation、btc_benchmark |
| /accounts/$accountId/trades | 全部/资产/币对视图、period/cumulative、统计明细与汇总 | /analysis/trade_pnl |
| /accounts/$accountId/positions | 真实quantity、市值、报价时间和估值状态 | /analysis/balances、/analysis/asset_allocation，共用at |
| /accounts/$accountId/daily | 账户/单资产每日表与曲线、issues | /analysis/asset_daily |
| /accounts/$accountId/events | 事件及修订历史，筛选、分页、有效/撤销标记 | GET /event/list |

概览分别标明资产变化模型ZENG_ASSET_CHANGE与交易统计模型ZENG_PERIOD_AGGREGATE，不合成一个含义不明的总收益。交易详情展示Bq/Bv、Sq/Sv、均价、matched/holding、分币种费用、总费/PT、closing/unrealized/total、ROI及diluted_cost；字段名按api.md。PT属于总费，不重复扣减。真实quantity与统计holding使用不同列名。

首版不增加页面改名/删账户、交易下单、注册、刷新Token、CSV上传或价格历史列表，这些不存在对应后端接口。创建账户直接调用现有POST；事件纠错/价格写入仍通过既有API/CLI，后续需要管理页面时另补交互设计。

## 5. 请求、类型与认证

成功请求必须返回完整ApiResponse<T>，不能只返回data而丢meta。金融读取校验data_version、rules_version、metric_basis和所需实际边界；配置/账户列表/健康等接口按api.md处理可选字段，不能强迫它们伪造账户版本。

```typescript
type DecimalString = string;
type NullableDecimal = DecimalString | null;
type DataVersion = string; // uint64字符串，不能转Number排序

interface ApiMeta {
  request_id: string;
  data_version?: DataVersion;
  rules_version?: string;
  metric_basis?: string;
  value_basis?: string;
}
interface ApiResponse<T> { data: T; meta: ApiMeta }
interface ApiErrorBody {
  error: {
    code: string;
    message: string;
    details?: { reason?: string; field?: string; event_id?: string };
  };
  request_id: string;
}
```

request.ts注入Authorization: Bearer TOKEN，禁止在请求参数/URL里传Token，Axios请求接受signal。Token保存在不启用persist的session store，连接成功清空输入框；退出、401或页面刷新后重新连接。断开连接先取消全部请求，再清空Query缓存和页面结果，并更新sessionEpoch，阻止旧请求回写。Token本身不进入queryKey、路由、local/sessionStorage、VITE环境、日志或错误上报。

错误对象保留httpStatus/code/reason/field/event_id/request_id，页面按稳定分类处理而不解析中文message。401统一清会话；409 DATA_CHANGED清历史分页再从第一页加载；409 UNSUPPORTED_DATA提示显式重建；400/422定位参数；501 NOT_IMPLEMENTED展示当前阶段未启用；503 UNAVAILABLE显示依赖不可用；网络/超时给出重试操作。取消请求不弹错误。写请求不自动重试，超时/5xx标记可能已提交，原身份/原修订重新确认，不制造新ID。

## 6. 查询状态与一致快照

前端从页面路由参数取得账户ID；HTTP GET在query发送account_id，POST在body发送account_id；URL搜索参数使用from_date、to_date、at及页面适用的asset/symbol/mode/page/page_size，事件历史另有event_id/history/data_version。Token不在URL。资产与币对互斥；cumulative只发to_date，不发from_date。日期是UTC日历字符串，明确结束日不含；持仓时点为UTC/Z且最多微秒，不用本地时区把YYYY-MM-DD变成前一天。

用户可选“区间末持仓估值”，把at明确设为to_date的UTC00:00；若另选at，则持仓/占比与期间指标分开标注。参数先经路由校验再请求，后端最终判定业务有效性；范围最长366日，取配置中的资产/币对，不硬编码多计价币已启用。

金融面板以一个查询结果原子发布快照，不能将六个独立useQuery返回的卡片任意拼在一起。snapshot.ts只做请求协调和元数据检查，不计算金融值：

1. positions先固定实际at、data_version和rules_version；summary固定实际from/to，默认范围必须采用响应值。
2. 使用固定的at和from/to并行读取allocation、daily、trade-pnl及benchmark；指定资产日曲线时也纳入同组。
3. 验证全部版本/规则相等、positions/allocation时点相等、全部期间响应的实际边界相等；同时检查各自metric_basis。request_id是每次请求标识，无需相等。
4. 完整成功才一次写入Query和页面；版本冲突整组丢弃，最多重取3组，耗尽显示“数据持续更新，请稍后刷新”。后端没有跨请求锁定历史版本的接口，不能假装客户端获得了服务器原子多接口事务。
5. 账户/筛选/会话变化立即abort并让旧generation失效。查询库自动retry关闭，避免与3组重试叠乘；窗口聚焦不悄悄重取部分卡片。手动刷新也必须走整组流程。

```mermaid
sequenceDiagram
    participant U as 用户
    participant Q as 快照协调与Query
    participant A as 后端API
    U->>Q: 账户/UTC区间/at，新的generation
    Q->>A: positions（指定或默认at）
    A-->>Q: 实际at、版本v、规则r
    Q->>A: summary（指定或默认区间）
    A-->>Q: 实际from/to及版本/规则
    Q->>A: daily + trade-pnl + benchmark + allocation
    A-->>Q: 各自业务值、版本、边界
    alt 版本/规则/边界一致且generation仍有效
        Q-->>U: 一次发布完整快照
    else 版本冲突
        Q->>Q: 丢弃整组，有界重取
        Q-->>U: 耗尽后明确提示刷新
    end
```

概览queryKey包含sessionEpoch/accountId/规范化日期与at/资产筛选，不包含Token；不同会话不得共用私密缓存。不启用跨账户或不同筛选的keepPreviousData；刷新时可保留完全相同参数的旧完整快照并明确标记旧版本/刷新中，不能将新卡片混入。其他独立页面仅取所需接口，多个面板比较时遵守相同契约。

空账户NO_EVENTS和只有当天输入NO_COMPLETE_DAYS不当作系统故障：显示可得到的实际持仓，期间指标保持未知并解释原因；返回独立的partial状态，不用空对象或零值假装完整快照。任意认证/网络/协议错误不能被当作这种正常partial吞掉。

事件历史第一页记录响应data_version，后续带data_version（第二页起必填）；409时清空全部页并重读，不拼接不同版本历史。分页参数和字段按api.md，不以读取最新接口推断旧页仍有效。

## 7. 金融字符串、图表与显示状态

金额/数量/价格/比率一直保存服务端字符串或null。禁止parseFloat后回写、用JSON number保存财务值、前端再算PNL/成本/收益率/ROI/占比或把各桶ROI相加。展示百分数时只允许精确的十进制移位/格式化，保留原始比率作明细；首版直接显示原始比率并说明0.1为10%也可。若以后引入格式化库，版本与舍入只影响显示，不能改变API值。

Recharts仅允许将已知且有限的值转Number绘图，保留rawValue供tooltip/表格原样显示。null仍为缺口，connectNulls=false，不补0、不画跨越未知日的折线。无法安全绘图的极值显示提示及精确表格，不改金额。已知"0"与未知null使用不同判断；零权益占比null不渲染全零饼图；负摊薄成本正常显示，不截成0。

页面状态至少区分未连接、加载、可用、刷新中、空账户、缺少完整日、部分估值缺失、持续版本变化和请求失败。缺价可保留真实数量，显示MISSING_PRICE/STALE_PRICE及对应asset/at；端点可知期间PNL但累计率未知时分别展示。每个快照显示实际区间、at、数据/规则版本与“仅已导入数据”说明。

桌面使用侧栏与内容区，窄屏折叠导航，长表局部滚动，不让整个页面横向溢出。页面组件复用psych-admin的UI和布局思路，颜色、密度和视觉方案在独立前端实施时确定；本设计不把已移除的页面截图作为新前端视觉模板或完成证据。

## 8. 开发与部署

开发时Vite提供前端页面，按 `/account/`、`/config/`、`/event/`、`/valuation_price/`、`/analysis/`、`/notification/` 前缀代理到后端 origin，保留原路径。Axios baseURL 使用空字符串（同域）或后端 origin；接口函数传完整业务路径，如 `/account/list`。健康接口按需单独代理。页面 `/accounts/...` 的路由参数只用于前端状态，HTTP账户通过query/body发送。

生产网关把上述业务前缀和健康路径优先转发到Go；API 的401/404/501/503原样返回，其余前端页面才允许SPA fallback。前端静态资源与后端分别发布，部署后检查深链接与业务404，后端不读前端dist。

当前Go未提供跨源CORS。优先采用同域反向代理；若将来确定必须跨源部署，再单独设计允许Origin、Authorization预检及凭据策略并补齐后端测试后启用。网关应转发 /notification/stream 的升级请求并保留 Origin。若代理改写 Host，后端通过 PNL_WS_ORIGINS 配置前端来源。

前端环境变量只放公开的应用标题和API路径；Token运行时输入，不在构建环境注入。首版不新增BFF、账户体系或全局服务容器。前端仓库自行提供pnpm dev/build/type-check/check/test等命令及独立部署说明，后端README和Compose保持Go交付流程。

## 9. 分步实施与验收

| 步骤 | 具体产物 | 通过条件 |
|---|---|---|
| F01 工程与协议 | 独立仓库、锁文件、Router/Query、环境与代理、Axios/DTO/schema | 安装/类型检查/构建通过；config真实可读，成功meta和错误request_id均保留 |
| F02 连接与账户 | 内存session、守卫、连接/退出、账户列表/创建 | 401/退出/刷新清会话和缓存；无角色/登录接口假设；创建支持201和幂等200 |
| F03 一致快照 | snapshot协调、UTC筛选、取消与partial状态 | 混data/rules版本整组丢弃；边界不同拒绝；最多3组；旧请求不覆盖新账户/筛选 |
| F04 完整分析页 | 概览、交易、真实持仓/占比、每日表图、基准与issues | G为资产9/交易9/权益110；修订后14/115；费用/PT/ROI/摊薄全部可见 |
| F05 历史与运行 | 修订分页、深链接、响应式、部署说明 | DATA_CHANGED从第一页重读；390px无页面溢出；API错误不落入SPA fallback |
| F06 联调交付 | 浏览器用例、截图、环境/前后端提交版本与Z27报告 | 与真实Go/MySQL/CSV联调，满足下列异常用例；不把Mock通过冒充端到端 |

重点行为测试：混data_version、混rules_version、at/实际区间不一致、切换账户/筛选中途返回、断开后的迟到响应、null与已知0、空账户/当天账户、缺价期间40而累计率null、费用资产扣量与统计holding区别、长小数字符串不失真、未知提交结果不自动重写。分别测试request适配、snapshot状态机及关键页面行为，不给每个薄组件机械加单测。

浏览器联调使用本地准备的合成 CSV、稳定事件身份和明确 UTC 区间，经真实CSV→HTTP→MySQL后查询；修订前后版本、重复导入不推进均需核对。测试数据为合成样例，不冒称交易所实盘。前端截图/脚本放独立前端仓库，本后端仅引用其最终联调记录，不继续携带旧Web资源。

前端可按[通知接口](api.md#api-15-get-notificationstream)订阅账户。收到通知后整组失效并重新查询，按版本忽略重复或过期消息。重连先同步当前版本。D05及后端multi_quote能力已实现，前端按config的资产/币对与规范化权重适配；不读取已移除的config.stage。当前本文件是设计产物，F01–F06、独立前端及Z27页面部分均未实施，不能记PASS。
