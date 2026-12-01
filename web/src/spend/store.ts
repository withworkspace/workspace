import { useEffect } from "react";
import { create } from "zustand";
import { getSpend, type SpendInfo, type SpendOf, useEvents } from "../api";

// What's spent on the missions and conversations the window has shown,
// held by what it's of: shown at once from what was read last, while it's
// read again. A mission's is read again as its topic (spend:<slug>) says
// it's moved, which is as crew sessions are read, every few minutes, and
// as runs end; a conversation's as the conversation moves on (a turn's
// spending is kept as it ends).

interface SpendStore {
  spent: Record<string, SpendInfo>;
  load: (of: SpendOf) => Promise<void>;
}

const keyOf = (of: SpendOf) => `${of.mission}/${of.conversation ?? ""}`;

export const useSpends = create<SpendStore>()((set) => ({
  spent: {},
  load: (of) =>
    getSpend(of).then(
      (s) => set((st) => ({ spent: { ...st.spent, [keyOf(of)]: s } })),
      () => {}, // kept as it was: a figure is never worth an error
    ),
}));

// useMissionSpend is what's spent on a mission, as last read, and
// followed while the page shows.
export function useMissionSpend(slug: string): SpendInfo | undefined {
  const of = { mission: slug };
  const s = useSpends((st) => st.spent[keyOf(of)]);
  useEvents(`spend:${slug}`, {
    hello: () => void useSpends.getState().load(of),
    changed: () => void useSpends.getState().load(of),
  });
  return s;
}

// useTalkSpend is what a conversation's spent (scope: its mission's slug,
// "" the workspace's), read again whenever moved says it's moved on.
export function useTalkSpend(scope: string, id: string, moved: string): SpendInfo | undefined {
  const s = useSpends((st) => st.spent[keyOf({ mission: scope, conversation: id })]);
  useEffect(() => {
    if (id) void useSpends.getState().load({ mission: scope, conversation: id });
  }, [scope, id, moved]);
  return id ? s : undefined;
}
