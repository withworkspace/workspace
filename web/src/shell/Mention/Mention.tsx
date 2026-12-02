import { type RefObject, useEffect, useId, useMemo, useRef, useState } from "react";
import { useLocation } from "react-router";
import type { Workspace } from "../../api";
import { useFrameHere } from "../../chrome/store";
import type { Asked, MentionKey } from "../../editor/mention";
import { useRefs } from "../../refs/known";
import type { Known } from "../../refs/refs";
import { FloatingList } from "../../ui/FloatingList";
import { usePlugins } from "../../workspace/store";
import { localItems } from "../find";
import { hereAt, nearIds, nearItems } from "../here";
import { mentionAsks, mentionName, mentions } from "../mention";
import { FindSection } from "../Palette/FindSection";
import { PaletteRow } from "../Palette/PaletteRow";
import { loadMemory, noteChosen, recentItems } from "../recent";
import { useAround } from "../useAround";
import { useFound } from "../useFound";
import { MentionNote } from "./MentionNote";

// Nothing's named where the web UI's names aren't known (inside a card):
// what's found is still found, by what the workspace says it has.
const nothingKnown: Known = { repos: new Map(), missions: [], pages: [], talks: [] };

// Mention is the list a box opens on @, while something's asked for
// (asked: what's typed after the @, where the @ is, and pick, which
// writes a name there). This is what it knows and does: what there is to
// name for what's typed, found as Find finds it (mention.ts, over
// find.ts: what the page holds, what the server answers, what's one link
// from where you are, where you've been), where its cursor is, and what a
// key or a press does. The keys are the box's (keys is how it hands them
// here); it's drawn as a FloatingList of Find's own sections and rows.
export default function Mention({ asked, workspace, keys }: { asked: Asked; workspace: Workspace; keys: RefObject<((k: MentionKey) => boolean) | undefined> }) {
  const plugins = usePlugins();
  const known = useRefs()?.known ?? nothingKnown;
  const location = useLocation();
  const frameHere = useFrameHere();
  const id = useId();
  const list = useRef<HTMLDivElement>(null);
  const [cursor, setCursor] = useState<string>(); // the id of the row the cursor's on

  const q = asked.q.trim();
  const local = useMemo(() => localItems(workspace, plugins), [workspace, plugins]);
  const memory = useMemo(() => loadMemory(workspace.root), [workspace.root]);
  const recent = useMemo(() => recentItems(memory.visits, local), [memory, local]);
  const here = useMemo(() => hereAt(location.pathname, location.search, workspace, known, frameHere), [location.pathname, location.search, workspace, known, frameHere]);
  const near = useAround(here);
  const linked = useMemo(() => (here ? nearItems(near, here, local, workspace.spaces) : []), [near, here, local, workspace.spaces]);
  const nearby = useMemo(() => nearIds(linked, near), [linked, near]);
  const found = useFound(q, mentionAsks(q));

  const built = useMemo(
    () => mentions({ q, local, found: found.groups, linked, recent, at: here?.id, near: nearby, memory, spaces: workspace.spaces, known }),
    [q, local, found.groups, linked, recent, here?.id, nearby, memory, workspace.spaces, known],
  );
  const rows = built.rows;
  const chosen = rows.findIndex((r) => r.id === cursor);
  const at = chosen >= 0 ? chosen : 0;
  const on = rows[at];
  // What it says with no rows: until the server's answered, that it's
  // looking. Words that follow an @ and name nothing aren't asking for
  // anything: the list isn't shown, and the keys are the box's.
  const looking = !!q && !found.done;
  const shown = rows.length > 0 || !/\s/.test(asked.q);

  // What's typed changed: the cursor's back on the first row.
  useEffect(() => setCursor(undefined), [q]);
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  }, [on?.id]);

  const pick = (it = on) => {
    const name = it && mentionName(it);
    if (!it || !name) return;
    noteChosen(workspace.root, q, it.id);
    asked.pick(name);
  };

  keys.current = (k) => {
    if (!shown) return false;
    if (k === "close") return true;
    // Nothing to pick from: the key's the box's, unless what there is
    // hasn't been answered yet (⏎ a moment early doesn't send).
    if (!rows.length) return k === "pick" && looking;
    if (k === "pick") pick();
    else setCursor(rows[(at + (k === "down" ? 1 : -1) + rows.length) % rows.length].id);
    return true;
  };
  useEffect(() => () => void (keys.current = undefined), [keys]);

  if (!shown) return null;
  return (
    <FloatingList id={id} anchor={asked.at} aria-label="Name something" list={list}>
      {built.sections.map((s) => (
        <FindSection key={s.group} label={s.title} title={s.group === "best" && built.sections.length === 1 ? undefined : s.title}>
          {s.items.map((it) => (
            <PaletteRow key={it.id} list={id} it={it} on={it.id === on?.id} section={s.group} onOver={() => it.id !== on?.id && setCursor(it.id)} onPick={() => pick(it)} />
          ))}
        </FindSection>
      ))}
      {!rows.length && <MentionNote>{looking ? "Looking…" : q ? `Nothing to name matches “${q}”.` : "Type to find a mission, a pull request, a document, a file…"}</MentionNote>}
    </FloatingList>
  );
}
