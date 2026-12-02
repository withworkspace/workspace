import type { SpaceRef } from "../api";
import { type Known, type PageRef, parseName, refName } from "../refs/refs";
import { build, type Built, few, type FoundGroup, type GroupKey, type Item, type Memory, type Section } from "./find";

// What a box that's written in offers after an @: the things of the
// workspace that have a name to write (a mission, a pull request, a
// document, a file), found as Find finds them (find.ts) and kept to
// those. Picking one writes its name where the @ was, as it would be
// typed by hand: the name's found again by whatever reads the words
// (refs/refs.ts), so nothing but the name is written.
//
// Never what there is to do, or a place: those aren't named. Not what the
// files say either (Find's % scope), and not what ws records found by
// what it says (a turn, a decision), which has no name of its own to
// write; a plugin's thing is the one of those that has (RAM-123).

// The kinds of row that have a name, by what an Item's id starts with.
const named = new Set(["mission", "page", "talk", "artifact", "pr", "file", "dir", "document", "thing"]);

// mentionOf is the ref a row is, if it's one that can be written: as its
// card has it, or read from the name Find copies.
export function mentionOf(it: Item): PageRef | undefined {
  if (it.said) return it.said.thing === "thing" && it.said.card?.kind === "thing" ? it.said.card : undefined;
  const kind = it.id.slice(0, it.id.indexOf(":"));
  if (!named.has(kind)) return undefined;
  if (it.card) return it.card;
  if (it.pull) return { kind: "pr", repo: it.pull.repo, number: it.pull.number };
  const read = it.ref ? parseName(it.ref) : undefined;
  if (!read) return undefined;
  const fits = kind === "pr" ? read.kind === "pr" : kind === "file" || kind === "dir" || kind === "document" ? read.kind === "file" || read.kind === "dir" : read.kind === kind;
  return fits ? read : undefined;
}

// mentionName is what picking a row writes: its ref's name.
export function mentionName(it: Item): string | undefined {
  const ref = mentionOf(it);
  return ref && refName(ref);
}

// The groups the list shows once something's typed, in their order, and
// how many of each: things with names of their own first, files last, so
// a letter or two that's in a hundred paths doesn't push a mission or a
// document off the list. These, and Find's own weights (find.ts: weight,
// for the best line), are what to change if a kind drowns the others out.
export const mentionGroups: { group: GroupKey; room: number }[] = [
  { group: "missions", room: 3 },
  { group: "pulls", room: 3 },
  { group: "documents", room: 3 },
  { group: "said", room: 3 }, // the plugins' things
  { group: "pages", room: 3 },
  { group: "talks", room: 3 },
  { group: "artifacts", room: 3 },
  { group: "files", room: 3 },
];

// Before anything's typed: what's one link from where you are, then where
// you've been.
const aroundRoom = 5;

// What the list calls a group that Find calls something else: a plugin's
// things are found among what ws records, and here they're all of it.
const titles: Partial<Record<GroupKey, string>> = { said: "From plugins" };

// mentionAsks is what to ask the server for after an @: what's typed read
// as a name, pull requests, files, documents, and what ws records (for
// the plugins' things among it). Nothing until something's typed.
export function mentionAsks(q: string): { kinds: string[]; limit: number } | undefined {
  return q.trim() ? { kinds: ["ref", "pulls", "files", "documents", "said"], limit: few } : undefined;
}

export interface Mentions {
  q: string;
  local: Item[]; // what the page holds (find.ts's localItems)
  found: FoundGroup[]; // what the server's answered, for this q
  linked?: Item[]; // what's one link from where you are
  recent?: Item[]; // where you've been
  at?: string; // the row where you are is: not offered before anything's typed
  near?: Set<string>;
  memory?: Memory;
  spaces?: SpaceRef[];
  known?: Known;
}

// mentions is the list for what's typed after an @: Find's own (build),
// of what can be named alone, in the list's order and room.
export function mentions(a: Mentions): Built {
  const can = (it: Item) => !!mentionOf(it);
  const found = a.found.flatMap((g): FoundGroup[] => {
    if (g.kind === "capsules") return [];
    // Of what ws records, a plugin's things alone: how many more there
    // are of them isn't known.
    if (g.kind === "said") return [{ ...g, results: g.results.filter((f) => f.thing === "thing" && f.card?.kind === "thing"), more: 0 }];
    return [g];
  });
  const built = build({
    q: a.q.trim(),
    scope: "all",
    local: a.local.filter(can),
    found,
    linked: a.linked?.filter(can),
    recent: a.recent?.filter(can),
    at: a.at,
    near: a.near,
    memory: a.memory,
    spaces: a.spaces,
    known: a.known,
  });
  const sections: Section[] = [];
  // A name is offered once, where it's first: a document found by what it
  // says is its file too, and picking either writes the same.
  const offered = new Set<string>();
  const cut = (s: Section, n: number) => {
    const items = s.items.filter((it) => {
      const name = mentionName(it);
      return !!name && !offered.has(name);
    });
    for (const it of items.slice(0, n)) offered.add(mentionName(it)!);
    if (items.length) sections.push({ ...s, title: titles[s.group] ?? s.title, items: items.slice(0, n), more: s.more + Math.max(0, items.length - n) });
  };
  const of = (g: GroupKey) => built.sections.find((s) => s.group === g);
  for (const g of ["best", "linked", "recent"] as const) {
    const s = of(g);
    if (s) cut(s, g === "best" ? 1 : aroundRoom);
  }
  for (const g of mentionGroups) {
    const s = of(g.group);
    if (s) cut(s, g.room);
  }
  return { sections, rows: sections.flatMap((s) => s.items) };
}
