import test from "node:test";
import assert from "node:assert/strict";
import { APIError, loadDashboard, chartSegments } from "./model.mjs";

const filters = { account: "demo", from: "", to: "", at: "", asset: "BTC" };
function mock({ alwaysMismatch = false, empty = false, wrongAt = false } = {}) {
  let reads = 0;
  const api = async (path) => {
    const url = new URL(path, "http://localhost");
    const endpoint = url.pathname.split("/").at(-1);
    if (endpoint === "positions") reads++;
    if (endpoint === "summary" && empty)
      throw new APIError(422, {
        error: { details: { reason: "NO_COMPLETE_DAYS" } },
      });
    const version =
      endpoint === "daily" && (alwaysMismatch || reads === 1)
        ? "999"
        : String(reads);
    const result = {
      meta: { data_version: version, rules_version: "v1" },
      data: {
        from_date: "2026-12-08",
        to_date: "2026-12-09",
        at: "2026-12-09T00:00:00Z",
        items: [],
      },
    };
    if (["daily", "trade-pnl", "btc"].includes(endpoint)) {
      assert.equal(url.searchParams.get("from_date"), "2026-12-08");
      assert.equal(url.searchParams.get("to_date"), "2026-12-09");
    }
    if (endpoint === "allocation") {
      assert.equal(url.searchParams.get("at"), "2026-12-09T00:00:00Z");
      if (wrongAt) result.data.at = "2026-12-09T00:00:01Z";
    }
    return result;
  };
  return { api, reads: () => reads };
}
test("mixed versions are discarded and the complete snapshot is retried", async () => {
  const m = mock();
  const result = await loadDashboard(m.api, filters);
  assert.equal(m.reads(), 2);
  assert.equal(result.meta.data_version, "2");
  assert.equal(result.daily.meta.data_version, "2");
});
test("continuous updates never return mixed cards", async () => {
  const m = mock({ alwaysMismatch: true });
  await assert.rejects(loadDashboard(m.api, filters), /不同版本/);
  assert.equal(m.reads(), 3);
});

test("matching input versions cannot mix different calculation rules", async () => {
  const m = mock();
  const api = async (path, options) => {
    const result = await m.api(path, options);
    if (!new URL(path, "http://localhost").pathname.endsWith("/positions"))
      result.meta.rules_version = "other-rules";
    return result;
  };
  await assert.rejects(loadDashboard(api, filters), /不同版本/);
});
test("valuation times must agree even when versions match", async () => {
  const m = mock({ wrongAt: true });
  await assert.rejects(loadDashboard(m.api, filters));
  assert.equal(m.reads(), 3);
});
test("current-day accounts retain real positions without inventing period PNL", async () => {
  const m = mock({ empty: true });
  const result = await loadDashboard(m.api, filters);
  assert.equal(result.emptyReason, "NO_COMPLETE_DAYS");
  assert.equal(result.summary, undefined);
  assert.equal(result.positions.data.at, result.allocation.data.at);
});
test("null creates a chart break; known zero and exact labels are retained", () => {
  const items = [
    { date: "1", pnl_usdt: "0" },
    { date: "2", pnl_usdt: null },
    { date: "3", pnl_usdt: "0.000000000000000001" },
    { date: "4", pnl_usdt: "2" },
  ];
  const s = chartSegments(items, "pnl_usdt");
  assert.deepEqual(
    s.map((v) => v.map((p) => p.index)),
    [[0], [2, 3]],
  );
  assert.equal(s[1][0].raw, "0.000000000000000001");
  assert.equal(s[0][0].value, 0);
  assert.equal(items[1].pnl_usdt, null);
});
test("cancelled refresh cannot produce a snapshot", async () => {
  const c = new AbortController();
  c.abort();
  await assert.rejects(loadDashboard(mock().api, filters, c.signal), {
    name: "AbortError",
  });
});
