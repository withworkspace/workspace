import type { SpendInfo, SpendLine } from "../api";

// What agents have spent, as pages show it: one figure for a mission or a
// conversation, and a mission's broken down, a row for each crew and one
// for each of the rest of what's spent on it (its orchestrator, checks,
// pull requests). The daemon prices it; here it's only added up and said.

// money is dollars as they're shown: two places, and less than a cent as
// that, so a little isn't shown as nothing.
export function money(n: number): string {
  if (n > 0 && n < 0.005) return "<$0.01";
  return dollars.format(n);
}

const dollars = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 2 });

// tokens is a count of tokens, short: 940, 61k, 9.3M.
export function tokens(n: number): string {
  if (n < 1000) return String(n);
  if (n < 1_000_000) return `${trim(n / 1000)}k`;
  return `${trim(n / 1_000_000)}M`;
}

const trim = (n: number) => (n >= 100 ? Math.round(n).toString() : n.toFixed(1).replace(/\.0$/, ""));

// Tokens are a line's or a row's four kinds.
export interface Tokens {
  input: number;
  output: number;
  cacheWrite: number;
  cacheRead: number;
}

// tokensSaid is the four, for a title: what's under a figure.
export function tokensSaid(t: Tokens): string {
  return `${tokens(t.input)} in · ${tokens(t.output)} out · ${tokens(t.cacheWrite)} cache write · ${tokens(t.cacheRead)} cache read`;
}

// modelName is a model as it's said: without what a harness adds to its
// name ("[context=300k,…]", "[1m]").
export function modelName(model: string): string {
  return model.replace(/\[.*$/, "") || "its default model";
}

// Figure is one figure for what's spent: what the priced lines come to,
// and what to say beside it.
export interface Figure {
  // nothing: nothing's been spent that ws knows of, and nothing's left
  // uncounted: there's no figure to show.
  nothing: boolean;
  // priced: some of it has a price. Without, the figure isn't a cost.
  priced: boolean;
  total: number;
  // list: every priced line is at ws's list price.
  list: boolean;
  // estimated: some of the total is ws's estimate.
  estimated: boolean;
  unpriced: string[];
  notCounted: string[];
  tokens: Tokens;
}

export function figureOf(s: SpendInfo | undefined): Figure {
  const lines = s?.lines ?? [];
  const priced = lines.filter((l) => l.cost !== null);
  return {
    nothing: !lines.length && !s?.notCounted?.length,
    priced: priced.length > 0,
    total: s?.total ?? 0,
    list: priced.length > 0 && priced.every((l) => l.priced === "list"),
    estimated: (s?.estimated ?? 0) > 0,
    unpriced: s?.unpriced ?? [],
    notCounted: s?.notCounted ?? [],
    tokens: sum(lines),
  };
}

// figureWords is the figure as it's shown: the cost, or why there's none.
export function figureWords(f: Figure): string {
  if (f.priced) return money(f.total);
  if (f.notCounted.length && !f.unpriced.length) return "Not counted";
  return "No price";
}

// SpendRow is one row of a breakdown: a crew, or one of the rest.
export interface SpendRow {
  key: string;
  // who: "c1", or what it was for ("Orchestrator").
  who: string;
  crew: boolean;
  steps: number[];
  models: string[];
  // cost is what its priced lines come to; unpriced, that some had no
  // price (cost is then what the rest came to).
  cost: number;
  priced: boolean;
  unpriced: boolean;
  estimated: boolean;
  tokens: Tokens;
}

// The rest of what's spent on a mission, after its crew, in this order.
const kinds: Record<string, string> = {
  orchestrate: "Orchestrator",
  check: "Checks",
  pr: "Pull requests",
  decisions: "Decisions",
  lessons: "Lessons",
  conversation: "Conversations",
};
const kindOrder = Object.keys(kinds);

// spendRows is a mission's spending as a row for each crew (by their
// number), then one for each kind of the rest.
export function spendRows(s: SpendInfo | undefined): SpendRow[] {
  const rows = new Map<string, SpendRow>();
  for (const l of s?.lines ?? []) {
    const crew = l.kind === "crew";
    const key = crew ? `crew:${l.subject ?? ""}` : l.kind;
    let r = rows.get(key);
    if (!r) {
      r = { key, who: crew ? l.subject || "crew" : (kinds[l.kind] ?? l.kind), crew, steps: [], models: [], cost: 0, priced: false, unpriced: false, estimated: false, tokens: none() };
      rows.set(key, r);
    }
    if (l.step && !r.steps.includes(l.step)) r.steps.push(l.step);
    const m = modelName(l.model);
    if (!r.models.includes(m)) r.models.push(m);
    if (l.cost === null) r.unpriced = true;
    else {
      r.cost += l.cost;
      r.priced = true;
    }
    r.estimated ||= !!l.estimated;
    add(r.tokens, l);
  }
  const out = [...rows.values()];
  for (const r of out) r.steps.sort((a, b) => a - b);
  const rank = (r: SpendRow) => (r.crew ? -1 : kindOrder.includes(r.key) ? kindOrder.indexOf(r.key) : kindOrder.length);
  return out.sort((a, b) => rank(a) - rank(b) || crewNumber(a.who) - crewNumber(b.who) || a.who.localeCompare(b.who));
}

const crewNumber = (who: string) => Number(who.replace(/^\D+/, "")) || 0;

// crewSpend is what one crew's spent, of a mission's spending.
export function crewSpend(s: SpendInfo | undefined, id: string): SpendRow | undefined {
  return spendRows(s).find((r) => r.crew && r.who === id);
}

// rowWords is a row's cost as it's shown: what its priced lines come to,
// or that it has no price.
export function rowWords(r: Pick<SpendRow, "priced" | "cost">): string {
  return r.priced ? money(r.cost) : "No price";
}

const none = (): Tokens => ({ input: 0, output: 0, cacheWrite: 0, cacheRead: 0 });

function add(t: Tokens, l: SpendLine) {
  t.input += l.input;
  t.output += l.output;
  t.cacheWrite += l.cacheWrite;
  t.cacheRead += l.cacheRead;
}

function sum(lines: SpendLine[]): Tokens {
  const t = none();
  for (const l of lines) add(t, l);
  return t;
}
