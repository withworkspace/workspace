import { useEffect, useState } from "react";
import { findStream, type FoundGroup, rematch } from "./find";

// FoundNow is what the server's answered for what's typed: a kind's group
// at a time, until it's done.
export interface FoundNow {
  q: string;
  groups: FoundGroup[];
  done: boolean;
}

// useFound asks the server for what the page doesn't hold of the
// workspace (files, pull requests, documents, what's typed read as a
// ref), as it's typed: Find's window (Palette.tsx) and the list a box
// opens on @ (Mention/useMention.ts) ask the same way. asks is the kinds
// and how many of each (find.ts's asks; undefined asks nothing). A new
// letter drops the last request, and until it's answered what the last
// answer had that still matches is shown, so the list doesn't empty
// between letters.
export function useFound(q: string, asks: { kinds?: string[]; limit: number } | undefined): FoundNow {
  const [found, setFound] = useState<FoundNow>({ q: "", groups: [], done: true });
  const kinds = asks?.kinds?.join(",");
  const limit = asks?.limit;
  useEffect(() => {
    if (limit === undefined) {
      setFound({ q, groups: [], done: true });
      return;
    }
    const drop = new AbortController();
    // Until it answers: what the last answer had that still matches.
    setFound((was) => ({
      q,
      groups: q && was.q && q.startsWith(was.q) ? rematch(was.groups, q) : [],
      done: false,
    }));
    const got: FoundGroup[] = [];
    findStream(q, kinds?.split(","), limit, drop.signal, (g) => {
      got.push(g);
      setFound((was) => ({
        q,
        done: false,
        groups: [...was.groups.filter((x) => x.kind !== g.kind), g],
      }));
    }).then(
      () => !drop.signal.aborted && setFound({ q, groups: got, done: true }),
      () => !drop.signal.aborted && setFound({ q, groups: got, done: true }),
    );
    return () => drop.abort();
  }, [q, kinds, limit]);
  return found;
}
