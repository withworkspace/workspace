import { describe, expect, it } from "vitest";
import type { SpendInfo, SpendLine } from "../api";
import { crewSpend, figureOf, figureWords, modelName, money, spendRows, tokens } from "./spend";

const line = (l: Partial<SpendLine>): SpendLine => ({ kind: "crew", harness: "claude", model: "claude-opus-5-5", input: 0, output: 0, cacheWrite: 0, cacheRead: 0, cost: 0, priced: "list", ...l });

const reminders: SpendInfo = {
  total: 13.47,
  estimated: 3.18,
  unpriced: ["codex/gpt-5.5"],
  lines: [
    line({ kind: "check", subject: "step 2", step: 2, harness: "codex", model: "gpt-5.5", input: 18000, cost: null, priced: "" }),
    line({ subject: "c1", step: 1, harness: "cursor-acp", model: "claude-opus-5-5[context=300k,effort=medium]", cacheRead: 9_300_000, cost: 3.18, estimated: true }),
    line({ subject: "c2", step: 2, model: "claude-fable-5-2", output: 44000, cost: 10.27 }),
    line({ kind: "orchestrate", subject: "run-1", model: "claude-haiku-5-5", cost: 0.012 }),
    line({ subject: "c10", step: 3, cost: 0.004 }),
  ],
};

describe("money", () => {
  it("says dollars to the cent, and a little as less than a cent", () => {
    expect(money(13.471)).toBe("$13.47");
    expect(money(0)).toBe("$0.00");
    expect(money(0.004)).toBe("<$0.01");
    expect(money(1234.5)).toBe("$1,234.50");
  });
  it("says tokens short", () => {
    expect([tokens(940), tokens(61_000), tokens(9_300_000), tokens(125_000_000)]).toEqual(["940", "61k", "9.3M", "125M"]);
  });
  it("names a model without what a harness adds", () => {
    expect(modelName("claude-opus-5-5[context=300k]")).toBe("claude-opus-5-5");
  });
});

describe("figureOf", () => {
  it("is the total, estimated in part, and says what's not priced", () => {
    const f = figureOf(reminders);
    expect(figureWords(f)).toBe("$13.47");
    expect(f.estimated).toBe(true);
    expect(f.list).toBe(true);
    expect(f.unpriced).toEqual(["codex/gpt-5.5"]);
  });
  it("isn't a cost where nothing has a price, or nothing was counted", () => {
    expect(figureWords(figureOf({ total: 0, lines: [line({ cost: null, priced: "" })], unpriced: ["codex/gpt-5.5"] }))).toBe("No price");
    const uncounted = figureOf({ total: 0, lines: [], notCounted: ["c3"] });
    expect(uncounted.nothing).toBe(false);
    expect(figureWords(uncounted)).toBe("Not counted");
    expect(figureOf({ total: 0, lines: [] }).nothing).toBe(true);
  });
  it("isn't at list price where a price was set", () => {
    expect(figureOf({ total: 1, lines: [line({ cost: 1, priced: "set" })] }).list).toBe(false);
  });
});

describe("spendRows", () => {
  it("is crew by number, then the rest in order, a crew's steps and models together", () => {
    const rows = spendRows(reminders);
    expect(rows.map((r) => r.who)).toEqual(["c1", "c2", "c10", "Orchestrator", "Checks"]);
    expect(rows[0]).toMatchObject({ steps: [1], models: ["claude-opus-5-5"], estimated: true, cost: 3.18 });
    expect(rows[4]).toMatchObject({ priced: false, unpriced: true, models: ["gpt-5.5"] });
  });
  it("adds up a crew carried on over steps", () => {
    const s: SpendInfo = { total: 3, lines: [line({ subject: "c1", step: 2, cost: 1, output: 5 }), line({ subject: "c1", step: 1, cost: 2, output: 7 })] };
    expect(crewSpend(s, "c1")).toMatchObject({ steps: [1, 2], cost: 3, tokens: { output: 12 } });
    expect(crewSpend(s, "c2")).toBeUndefined();
  });
});
