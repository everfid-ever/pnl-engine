import { APIError, loadDashboard, chartSegments } from "./model.mjs";

const $ = (id) => document.getElementById(id);
const node = (tag, text, className) => {
  const e = document.createElement(tag);
  if (text != null) e.textContent = text;
  if (className) e.className = className;
  return e;
};
const show = (value) => (value == null ? "—" : String(value));
let token = "",
  generation = 0,
  controller = null;
function notice(text, error = false) {
  $("notice").textContent = text;
  $("notice").classList.toggle("error", error);
}
function clear() {
  $("results").hidden = true;
  $("snapshot").textContent = "尚未载入快照";
}
function disconnect(message = "已断开连接。Token 和页面快照已清除。") {
  generation++;
  controller?.abort();
  token = "";
  $("token").value = "";
  $("workspace").hidden = true;
  $("logout").hidden = true;
  $("connection").textContent = "未连接";
  $("connect-form").hidden = false;
  $("connection-panel").hidden = false;
  clear();
  for (const id of [
    "trade-rows",
    "trade-totals",
    "flows",
    "benchmark",
    "position-table",
    "allocation-table",
    "daily-table",
    "pnl-chart",
    "rate-chart",
    "issues",
  ])
    $(id).replaceChildren();
  for (const id of [
    "asset-pnl",
    "trade-pnl",
    "end-equity",
    "return-rate",
    "position-at",
    "equity-date",
  ])
    $(id).textContent = "—";
  $("account").replaceChildren();
  for (const id of ["from", "to", "at", "new-id", "new-name"]) $(id).value = "";
  $("refresh").disabled = false;
  notice(message);
}
async function api(path, options = {}) {
  const headers = { Authorization: `Bearer ${token}` };
  if (options.body != null) headers["Content-Type"] = "application/json";
  const response = await fetch(path, {
    ...options,
    headers,
    cache: "no-store",
    credentials: "omit",
    redirect: "error",
  });
  const body = await response.json();
  if (!response.ok) throw new APIError(response.status, body);
  return body;
}
function problem(error) {
  if (error.name === "AbortError") return;
  if (error.status === 401) {
    disconnect("认证失效，请重新连接。");
    return;
  }
  clear();
  notice(
    `${error.message}${error.requestID ? ` · 请求 ${error.requestID}` : ""}`,
    true,
  );
}
async function accounts(preferred) {
  const ticket = generation;
  const result = await api("/api/v1/accounts");
  if (ticket !== generation || !token) return false;
  $("account").replaceChildren();
  for (const a of result.data.items) {
    const o = node("option", `${a.name} · ${a.account_id}`);
    o.value = a.account_id;
    $("account").append(o);
  }
  if (preferred && result.data.items.some((a) => a.account_id === preferred))
    $("account").value = preferred;
  if (!result.data.items.length) {
    const o = node("option", "暂无账户，请先创建");
    o.value = "";
    $("account").append(o);
    $("create-account").open = true;
    clear();
    notice("连接成功。创建分析账户，再通过 CLI 导入价格和事件。");
    return false;
  }
  return true;
}
$("connect-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  token = $("token").value.trim();
  $("token").value = "";
  const ticket = ++generation;
  try {
    const config = await api("/api/v1/config");
    if (ticket !== generation) return;
    $("daily-asset").replaceChildren();
    const all = node("option", "账户汇总");
    all.value = "";
    $("daily-asset").append(all);
    for (const a of config.data.assets) {
      const option = node("option", a.asset);
      option.value = a.asset;
      $("daily-asset").append(option);
    }
    $("workspace").hidden = false;
    $("logout").hidden = false;
    $("connect-form").hidden = true;
    $("connection-panel").hidden = true;
    $("connection").textContent = "已连接 · 按需刷新";
    if (await accounts()) await refresh();
  } catch (error) {
    if (ticket === generation) problem(error);
  }
});
$("logout").addEventListener("click", () => disconnect());
$("create-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const ticket = ++generation;
  controller?.abort();
  const id = $("new-id").value;
  try {
    await api("/api/v1/accounts", {
      method: "POST",
      body: JSON.stringify({ account_id: id, name: $("new-name").value }),
    });
    if (ticket !== generation) return;
    if (await accounts(id)) await refresh();
    $("create-account").open = false;
  } catch (error) {
    if (ticket === generation) problem(error);
  }
});
async function refresh() {
  if (!token || !$("account").value) return;
  if (Boolean($("from").value) !== Boolean($("to").value)) {
    notice("开始日与结束日需要同时填写。", true);
    clear();
    return;
  }
  const ticket = ++generation;
  controller?.abort();
  controller = new AbortController();
  clear();
  $("refresh").disabled = true;
  notice("正在读取同版本数据…");
  const filters = {
    account: $("account").value,
    from: $("from").value,
    to: $("to").value,
    at: $("at").value.trim(),
    asset: $("daily-asset").value,
  };
  try {
    const bundle = await loadDashboard(api, filters, controller.signal);
    if (ticket !== generation) return;
    render(bundle, filters);
  } catch (error) {
    if (ticket === generation) problem(error);
  } finally {
    if (ticket === generation) $("refresh").disabled = false;
  }
}
for (const id of ["from", "to", "at"])
  $(id).addEventListener("input", () => {
    generation++;
    controller?.abort();
    $("refresh").disabled = false;
    clear();
    notice("查询条件已改变，请刷新分析。");
  });
$("filters").addEventListener("submit", (event) => {
  event.preventDefault();
  refresh();
});
$("account").addEventListener("change", () => {
  $("from").value = "";
  $("to").value = "";
  refresh();
});
$("daily-asset").addEventListener("change", () => refresh());
$("period-at").addEventListener("click", () => {
  if (!$("to").value) {
    notice("先填写区间结束日，再按该日零点估值。", true);
    return;
  }
  $("at").value = `${$("to").value}T00:00:00Z`;
  refresh();
});
function metric(id, value) {
  $(id).textContent = show(value);
  $(id).classList.toggle(
    "negative",
    typeof value === "string" && value.startsWith("-"),
  );
}
function facts(target, rows) {
  target.replaceChildren();
  for (const [label, value] of rows) {
    const group = node("div");
    group.append(node("dt", label), node("dd", show(value)));
    target.append(group);
  }
}
function table(target, columns, rows) {
  target.replaceChildren();
  if (!rows.length) {
    target.append(node("p", "暂无可展示记录。", "empty"));
    return;
  }
  const t = node("table"),
    head = node("thead"),
    tr = node("tr");
  for (const c of columns) tr.append(node("th", c[0]));
  head.append(tr);
  const body = node("tbody");
  for (const row of rows) {
    const tr = node("tr");
    for (const c of columns)
      tr.append(
        node("td", show(typeof c[1] === "function" ? c[1](row) : row[c[1]])),
      );
    body.append(tr);
  }
  t.append(head, body);
  target.append(t);
}
const statuses = {
  COMPLETE: "估值完整",
  MISSING_PRICE: "缺少价格",
  STALE_PRICE: "价格陈旧",
};
const fees = (row) =>
  Object.entries(row.fee_by_asset || {})
    .map(([asset, value]) => `${asset} ${value}`)
    .join(" / ") || "0";
function render(bundle, filters) {
  const summary = bundle.summary?.data,
    trades = bundle.trades?.data,
    positions = bundle.positions.data,
    allocation = bundle.allocation.data;
  metric("asset-pnl", summary?.pnl_usdt);
  metric("trade-pnl", trades?.totals.total_pnl_usdt);
  metric("end-equity", summary?.end_equity_usdt);
  metric("return-rate", summary?.cumulative_pnl_rate);
  $("equity-date").textContent = summary
    ? `${summary.to_date} 00:00 UTC`
    : "尚无完整日";
  $("snapshot").textContent =
    `${filters.account} · 数据版本 v${bundle.meta.data_version} · 规则 ${bundle.meta.rules_version}${summary ? ` · 区间 ${summary.from_date} → ${summary.to_date}（UTC）` : ""}`;
  if (summary) {
    $("from").value = summary.from_date;
    $("to").value = summary.to_date;
  }
  const daily = bundle.daily?.data?.items || [];
  draw($("pnl-chart"), daily, "pnl_usdt");
  draw($("rate-chart"), daily, "cumulative_pnl_rate");
  facts($("flows"), [
    ["期初权益 · USDT", summary?.start_equity_usdt],
    ["期末权益 · USDT", summary?.end_equity_usdt],
    ["外部流入 · USDT", summary?.external_in_usdt],
    ["外部流出 · USDT", summary?.external_out_usdt],
  ]);
  const benchmark = bundle.benchmark?.data;
  facts($("benchmark"), [
    ["起点价格 · USDT", benchmark?.start_price_usdt],
    ["终点价格 · USDT", benchmark?.end_price_usdt],
    ["BTC 收益比率", benchmark?.btc_return_rate],
    [
      "估值区间",
      benchmark ? `${benchmark.from_date} → ${benchmark.to_date}` : null,
    ],
  ]);
  $("trade-totals").replaceChildren();
  const totals = trades?.totals;
  for (const [label, key] of [
    ["统计买入值 · USDT", "total_buy_value_usdt"],
    ["统计卖出值 · USDT", "total_sell_value_usdt"],
    ["总费用 · USDT", "total_fee_value_usdt"],
    ["其中 PT · USDT", "pt_fee_value_usdt"],
    ["整体 ROI · 比率", "roi"],
  ]) {
    const e = node("div", null, "fact");
    e.append(node("span", label), node("strong", show(totals?.[key])));
    $("trade-totals").append(e);
  }
  $("trade-rows").replaceChildren();
  for (const row of trades?.items || []) {
    const d = node("details", null, "trade-card"),
      s = node("summary");
    s.append(
      node("h3", row.symbol || row.asset),
      node("span", `总盈亏 ${show(row.total_pnl_usdt)} USDT  ＋`),
    );
    d.append(s);
    const dl = node("dl", null, "facts");
    facts(dl, [
      ["统计买入数量", row.total_buy_base_amount],
      ["统计买入值 · USDT", row.total_buy_value_usdt],
      ["统计卖出数量", row.total_sell_base_amount],
      ["统计卖出值 · USDT", row.total_sell_value_usdt],
      ["买入均价 · USDT", row.average_buy_price_usdt],
      ["卖出均价 · USDT", row.average_sell_price_usdt],
      ["配对数量", row.matched_base_amount],
      ["统计剩余量", row.holding_base_amount],
      ["已实现盈亏 · USDT", row.closing_pnl_usdt],
      ["未实现盈亏 · USDT", row.unrealized_pnl_usdt],
      ["总盈亏 · USDT", row.total_pnl_usdt],
      ["ROI · 比率", row.roi],
      ["摊薄成本 · USDT", row.diluted_cost_usdt],
      ["分币种费用", fees(row)],
      ["总费用 · USDT", row.total_fee_value_usdt],
      ["其中 PT · USDT", row.pt_fee_value_usdt],
      ["期末选价 · USDT", row.last_price_usdt],
    ]);
    d.append(dl);
    $("trade-rows").append(d);
  }
  if (!trades?.items.length)
    $("trade-rows").append(node("p", "所选周期暂无交易统计。", "empty"));
  $("position-at").textContent =
    `时点 ${positions.at} · 权益 ${show(positions.equity_usdt)} USDT`;
  table(
    $("position-table"),
    [
      ["资产", "asset"],
      ["实际数量 · 已扣费用", "quantity"],
      ["市值 · USDT", "market_value_usdt"],
      ["选价 · USDT", "mark_price_usdt"],
      ["观测时间", "mark_at"],
      ["状态", (r) => statuses[r.valuation_status] || r.valuation_status],
    ],
    positions.items,
  );
  table(
    $("allocation-table"),
    [
      ["资产", "asset"],
      ["市值 · USDT", "market_value_usdt"],
      ["占比 · 比率", "ratio"],
    ],
    allocation.items,
  );
  $("rate-scope").textContent = filters.asset || "账户汇总";
  $("daily-scope").textContent = filters.asset || "账户汇总";
  table(
    $("daily-table"),
    [
      ["UTC 日期", "date"],
      ["期初价值", "opening_value_usdt"],
      ["期末价值", "closing_value_usdt"],
      ["外部流入", "external_in_usdt"],
      ["外部流出", "external_out_usdt"],
      ["资产盈亏", "pnl_usdt"],
      ["日收益率 · 比率", "daily_pnl_rate"],
      ["累计收益率 · 比率", "cumulative_pnl_rate"],
    ],
    daily,
  );
  const unique = new Map();
  for (const group of [
    summary?.issues,
    trades?.issues,
    positions.issues,
    allocation.issues,
    benchmark?.issues,
    ...daily.map((x) => x.issues),
  ])
    for (const issue of group || [])
      unique.set(`${issue.asset}/${issue.at}/${issue.reason}`, issue);
  $("issues").replaceChildren();
  for (const issue of unique.values())
    $("issues").append(
      node(
        "li",
        `${issue.asset} · ${issue.at} · ${statuses[issue.reason] || issue.reason}`,
      ),
    );
  if (!unique.size)
    $("issues").append(node("li", "当前查询没有估值缺失提示。"));
  $("issues-title").textContent = `估值与数据说明 · ${unique.size} 条提示`;
  $("results").hidden = false;
  notice(
    bundle.emptyReason === "NO_EVENTS"
      ? "账户尚无有效事件。可先导入价格，再导入事件。"
      : bundle.emptyReason === "NO_COMPLETE_DAYS"
        ? "目前仅有当天输入，尚无完整 UTC 日；实际持仓可正常查看。"
        : "已载入同版本快照。— 表示未知；本页按需刷新，不表示实时源数据已完整。",
  );
}
function draw(target, items, key) {
  target.replaceChildren();
  const segments = chartSegments(items, key),
    points = segments.flat();
  if (!points.length) {
    target.append(node("p", "暂无已知估值，曲线保持为空。", "empty"));
    return;
  }
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 560 230");
  svg.setAttribute("role", "img");
  svg.setAttribute(
    "aria-label",
    key === "pnl_usdt" ? "每日资产盈亏" : "累计收益率",
  );
  const element = (tag, attrs, text) => {
    const e = document.createElementNS(ns, tag);
    for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
    if (text != null) e.textContent = text;
    svg.append(e);
    return e;
  };
  let min = Math.min(0, ...points.map((p) => p.value)),
    max = Math.max(0, ...points.map((p) => p.value));
  if (min === max) {
    min -= 1;
    max += 1;
  }
  const x = (i) => 55 + (items.length > 1 ? i / (items.length - 1) : 0.5) * 480;
  const y = (v) => 190 - ((v - min) / (max - min)) * 165;
  for (let i = 0; i < 4; i++) {
    const value = min + ((max - min) * i) / 3,
      at = y(value);
    element("line", { x1: 55, x2: 535, y1: at, y2: at, class: "grid" });
    element(
      "text",
      { x: 4, y: at + 4, class: "axis" },
      Number(value.toPrecision(4)).toString(),
    );
  }
  element("line", { x1: 55, x2: 535, y1: y(0), y2: y(0), class: "zero" });
  for (const segment of segments) {
    element("path", {
      d: segment
        .map((p, i) => `${i ? "L" : "M"}${x(p.index)},${y(p.value)}`)
        .join(" "),
      class: "line",
      "data-points": segment.length,
    });
    for (const p of segment) {
      const dot = element("circle", {
        cx: x(p.index),
        cy: y(p.value),
        r: 3,
        class: "dot",
      });
      const title = document.createElementNS(ns, "title");
      title.textContent = `${p.date} · ${p.raw}`;
      dot.append(title);
    }
  }
  element("text", { x: 55, y: 222, class: "axis" }, items[0].date);
  element(
    "text",
    { x: 535, y: 222, class: "axis", "text-anchor": "end" },
    items.at(-1).date,
  );
  target.append(svg);
}
window.addEventListener("pagehide", () => {
  token = "";
  $("token").value = "";
});
