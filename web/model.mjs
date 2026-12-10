// Financial values remain server-provided strings. Number is used only for SVG
// coordinates; neither chart geometry nor formatting feeds back into API data.
export class APIError extends Error {
  constructor(status, body) {
    super(body?.error?.message || "请求未完成");
    this.status = status;
    this.code = body?.error?.code;
    this.reason = body?.error?.details?.reason;
    this.requestID = body?.request_id;
  }
}
function query(values) {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(values))
    if (v !== "" && v != null) p.set(k, v);
  const s = p.toString();
  return s ? `?${s}` : "";
}
function consistent(envelopes) {
  const first = envelopes[0]?.meta;
  if (!first || typeof first.data_version !== "string" || !first.rules_version)
    return false;
  return envelopes.every(
    (e) =>
      e?.meta?.data_version === first.data_version &&
      e?.meta?.rules_version === first.rules_version,
  );
}
export async function loadDashboard(api, filters, signal) {
  const base = `/api/v1/accounts/${encodeURIComponent(filters.account)}`;
  for (let attempt = 0; attempt < 3; attempt++) {
    if (signal?.aborted) throw new DOMException("已取消", "AbortError");
    const positions = await api(
      `${base}/positions${query({ at: filters.at })}`,
      { signal },
    );
    let summary;
    try {
      summary = await api(
        `${base}/summary${query({ from_date: filters.from, to_date: filters.to })}`,
        { signal },
      );
    } catch (error) {
      if (
        !(error instanceof APIError) ||
        !["NO_EVENTS", "NO_COMPLETE_DAYS"].includes(error.reason)
      )
        throw error;
      const allocation = await api(
        `${base}/allocation${query({ at: positions.data.at })}`,
        { signal },
      );
      if (
        consistent([positions, allocation]) &&
        positions.data.at === allocation.data.at
      )
        return {
          positions,
          allocation,
          emptyReason: error.reason,
          meta: positions.meta,
        };
      continue;
    }
    const dates = {
      from_date: summary.data.from_date,
      to_date: summary.data.to_date,
    };
    const [daily, trades, benchmark, allocation] = await Promise.all([
      api(`${base}/daily${query({ ...dates, asset: filters.asset })}`, {
        signal,
      }),
      api(`${base}/trade-pnl${query(dates)}`, { signal }),
      api(`${base}/benchmark/btc${query(dates)}`, { signal }),
      api(`${base}/allocation${query({ at: positions.data.at })}`, { signal }),
    ]);
    const periodAgrees = [daily, trades, benchmark].every(
      (e) =>
        e.data.from_date === dates.from_date &&
        e.data.to_date === dates.to_date,
    );
    if (
      consistent([positions, summary, daily, trades, benchmark, allocation]) &&
      periodAgrees &&
      positions.data.at === allocation.data.at
    )
      return {
        positions,
        summary,
        daily,
        trades,
        benchmark,
        allocation,
        meta: positions.meta,
      };
  }
  throw new Error("数据正在更新，未展示不同版本的卡片。请稍后刷新。");
}
export function chartSegments(items, key) {
  const segments = [];
  let segment = [];
  items.forEach((item, index) => {
    const raw = item[key];
    const number = typeof raw === "string" ? Number(raw) : NaN;
    if (raw == null || !Number.isFinite(number)) {
      if (segment.length) segments.push(segment);
      segment = [];
    } else segment.push({ index, date: item.date, raw, value: number });
  });
  if (segment.length) segments.push(segment);
  return segments;
}
