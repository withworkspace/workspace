import type { Meta, StoryObj } from "@storybook/react-vite";
import { SpendFigure } from "./SpendFigure";

// What something's cost, said small, where it's shown: a mission's
// details, a crew's bar, a conversation's reply box.

const meta: Meta = { title: "Spend/SpendFigure" };
export default meta;

export const Figures: StoryObj = {
  render: () => (
    <div className="page" style={{ display: "grid", gap: 12, justifyItems: "start" }}>
      <SpendFigure words="$13.47" note="at list price" title="61k in · 98k out · 380k cache write · 21M cache read" />
      <SpendFigure words="$3.18" estimated title="Estimated: cursor-acp doesn't say what it spends" />
      <SpendFigure words="<$0.01" />
      <SpendFigure dim words="$0.70" title="In a reply box's foot, beside the model" />
      <SpendFigure words="No price" note="codex/gpt-5.5" />
      <SpendFigure words="Not counted" note="c3 runs in a terminal ws can't read" />
    </div>
  ),
};
