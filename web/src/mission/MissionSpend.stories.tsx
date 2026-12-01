import type { Meta, StoryObj } from "@storybook/react-vite";
import type { SpendInfo, SpendLine } from "../api";
import { figureOf, spendRows } from "../spend/spend";
import { MissionSpend } from "./MissionSpend";

// What a mission's cost so far, among what's known of it in its details:
// the figure, and what it opens, a row for each crew and the rest, and
// what isn't in it.

const meta: Meta = { title: "Mission/MissionSpend" };
export default meta;

const line = (l: Partial<SpendLine>): SpendLine => ({ kind: "crew", harness: "claude", model: "claude-opus-5-5", input: 900, output: 38000, cacheWrite: 150000, cacheRead: 9_400_000, cost: 0, priced: "list", ...l });

const darkMode: SpendInfo = {
  total: 14.42,
  lines: [
    line({ subject: "c1", step: 1, cost: 11.99 }),
    line({ subject: "c1", step: 2, cost: 2.38 }),
    line({ kind: "orchestrate", subject: "run-1", model: "claude-haiku-5-5", cost: 0.031 }),
    line({ kind: "check", subject: "step 1", step: 1, model: "claude-haiku-5-5", cost: 0.019 }),
  ],
};

const reminders: SpendInfo = {
  total: 13.47,
  estimated: 3.18,
  unpriced: ["codex/gpt-5.5"],
  lines: [
    line({ subject: "c1", step: 1, harness: "cursor-acp", model: "claude-opus-5-5[context=300k,effort=medium,fast=false]", cost: 3.18, estimated: true }),
    line({ subject: "c2", step: 2, model: "claude-fable-5-2", cost: 10.27 }),
    line({ kind: "orchestrate", subject: "run-1", model: "claude-haiku-5-5", cost: 0.027 }),
    line({ kind: "check", subject: "step 2", step: 2, harness: "codex", model: "gpt-5.5", cost: null, priced: "" }),
  ],
};

const terminal: SpendInfo = { total: 0, lines: [], notCounted: ["c1"] };

const at = (s: SpendInfo, open?: boolean) => (
  <div className="page" style={{ minHeight: open ? 300 : undefined }}>
    <MissionSpend figure={figureOf(s)} rows={spendRows(s)} open={open} />
  </div>
);

export const Shut: StoryObj = { render: () => at(darkMode) };
export const Open: StoryObj = { render: () => at(darkMode, true) };
export const EstimatedAndUnpriced: StoryObj = { render: () => at(reminders, true) };
export const NotCounted: StoryObj = { render: () => at(terminal, true) };
