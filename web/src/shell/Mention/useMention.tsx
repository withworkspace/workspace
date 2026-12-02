import { lazy, type ReactNode, Suspense, useMemo, useRef, useState } from "react";
import type { Asked, MentionHost, MentionKey } from "../../editor/mention";
import { useWorkspaceIfRead } from "../../workspace/store";

// The list (and Find, which it's made of) loads apart from the box, which
// is drawn on every page: soon, while the page is idle, as the box's own
// editor does.
const load = () => import("./Mention");
const Mention = lazy(load);
if (typeof window !== "undefined") {
  const idle = window.requestIdleCallback ?? ((fn: () => void) => window.setTimeout(fn, 200));
  idle(() => void load());
}

export interface Mentioning {
  // What a box's editor asks (editor/mention.ts), or none where nothing's
  // offered.
  host?: MentionHost;
  // The list, while something's asked for: drawn beside the box (it places
  // itself by the @).
  list: ReactNode;
}

// useMention is a box that's written in, offering what there is to name
// when @ is typed in it (RichTextArea.tsx). The editor says what's asked
// for and hands on the keys pressed meanwhile; the list (Mention.tsx) is
// drawn only while something is, so a box that's never asked reads
// nothing.
export function useMention({ enabled = true }: { enabled?: boolean } = {}): Mentioning {
  const workspace = useWorkspaceIfRead();
  const [asked, setAsked] = useState<Asked>();
  const keys = useRef<((k: MentionKey) => boolean) | undefined>(undefined);
  const on = enabled && !!workspace;
  // A key before the list's there to hear it (it's loading): ⏎ is kept
  // from sending, and the rest are the box's.
  const host = useMemo<MentionHost | undefined>(() => (on ? { asks: setAsked, key: (k) => (keys.current ? keys.current(k) : k === "pick") } : undefined), [on]);
  return {
    host,
    list:
      on && asked ? (
        <Suspense fallback={null}>
          <Mention asked={asked} workspace={workspace} keys={keys} />
        </Suspense>
      ) : null,
  };
}
