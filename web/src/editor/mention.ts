import { type EditorState, Plugin, PluginKey, type Transaction } from "prosemirror-state";
import type { EditorView } from "prosemirror-view";

// Naming something by asking for it: @ typed in a box that's written in,
// then a few letters of what's meant, and a list of what there is to name
// to pick from. Picking writes the thing's name over the @ and what was
// typed after it, as it would be written by hand: nothing's kept of the @,
// and the name is a ref because it's found as one (refs.ts), not because
// it was picked.
//
// The box says what's asked for (here); the list, and what's in it, are
// the page's (MentionHost: shell/Mention/useMention.tsx).

// Asking is what's being asked for after an @: the letters typed since,
// and where the @ and the cursor are in the document.
export interface Asking {
  q: string;
  from: number;
  to: number;
}

// Asked is what the page is told: what's typed after the @, where the @
// is in the window (for the list to be placed by), and pick, which writes
// a name in its place.
export interface Asked {
  q: string;
  at: { readonly isConnected: boolean; getBoundingClientRect(): { top: number; left: number; bottom: number; right: number } };
  pick(name: string): void;
}

// MentionKey is a key the list has while it's open: the cursor up or down
// it, the row it's on picked, the list closed.
export type MentionKey = "up" | "down" | "pick" | "close";

// MentionHost is the page: asks is what's asked for as it's typed (none:
// nothing is, now), and key a key pressed meanwhile, which is the list's
// if it says so (it doesn't when it has nothing to show: the key's the
// box's, as ever).
export interface MentionHost {
  asks(a: Asked | undefined): void;
  key(k: MentionKey): boolean;
}

// The most that's read as asked for: more than this is a sentence that
// happens to follow an @.
const longest = 40;

// mentionIn reads the words before the cursor in their block: the @ that
// begins a word nearest the cursor, and what's typed since, if that could
// be asking for something. An @ inside a word isn't one (demo@4f2a9c1 is a
// commit, sam@example.com an address); what's asked for doesn't begin
// with a space, and has no other @ in it.
export function mentionIn(before: string): { at: number; q: string } | undefined {
  const at = before.lastIndexOf("@");
  if (at < 0) return undefined;
  if (at > 0 && !/[\s([{"'“‘]/.test(before[at - 1])) return undefined;
  const q = before.slice(at + 1);
  if (q.length > longest || /^\s/.test(q) || q.includes("￼")) return undefined;
  return { at, q };
}

interface State {
  asking?: Asking;
  // The @ a list was closed at (Escape, or the box left): it's not asked
  // for again there.
  closed?: number;
}

const mentionKey = new PluginKey<State>("mention");

function read(state: EditorState): Asking | undefined {
  const { selection } = state;
  if (!selection.empty) return undefined;
  const $at = selection.$from;
  if (!$at.parent.isTextblock || $at.parent.type.spec.code) return undefined;
  if ((state.storedMarks ?? $at.marks()).some((m) => m.type.spec.code)) return undefined;
  // What isn't text (a picture) is one character, as it's one place.
  const m = mentionIn($at.parent.textBetween(0, $at.parentOffset, undefined, "￼"));
  return m && { q: m.q, from: $at.start() + m.at, to: selection.from };
}

// asking is what's asked for in a box now, if anything is.
export const asking = (state: EditorState): Asking | undefined => mentionKey.getState(state)?.asking;

// mentionPlugin follows what's typed after an @, and tells the page. It
// begins as something's typed (an @ already in a draft, with the cursor
// put after it, asks for nothing), goes on while the cursor's in what's
// typed after it, and ends when it's picked, closed, or no longer reads
// as asking.
export function mentionPlugin(host: () => MentionHost | undefined): Plugin {
  return new Plugin<State>({
    key: mentionKey,
    state: {
      init: () => ({}),
      apply(tr, was, _old, state) {
        const shut = was.closed === undefined ? undefined : tr.mapping.map(was.closed);
        if (tr.getMeta(mentionKey) === "close") return { closed: was.asking?.from ?? shut };
        const now = read(state);
        if (!now) return {};
        if (now.from === shut) return { closed: shut };
        if (!was.asking && !tr.docChanged) return {};
        return { asking: now };
      },
    },
    view(view) {
      let told: Asking | undefined;
      let at: Asked["at"] | undefined;
      const tell = (v: EditorView) => {
        const now = asking(v.state);
        if (now?.q === told?.q && now?.from === told?.from && now?.to === told?.to) return;
        // The same @ is the same place: the list isn't placed again for
        // each letter.
        if (!now || now.from !== told?.from) {
          const from = now?.from ?? 0;
          at = now && { get isConnected() { return v.dom.isConnected; }, getBoundingClientRect: () => v.coordsAtPos(Math.min(from, v.state.doc.content.size)) };
        }
        told = now;
        host()?.asks(
          now && at
            ? {
                q: now.q,
                at,
                pick(name) {
                  const tr = picked(v.state, name);
                  if (tr) v.dispatch(tr.scrollIntoView());
                  v.focus();
                },
              }
            : undefined,
        );
      };
      tell(view);
      return {
        update: tell,
        destroy: () => {
          if (told) host()?.asks(undefined);
        },
      };
    },
    props: {
      handleDOMEvents: {
        // The box left: the list goes with it.
        blur(v) {
          if (asking(v.state)) v.dispatch(closed(v.state));
          return false;
        },
      },
    },
  });
}

// picked is name written where the @ and what was typed after it are,
// with a space after it to go on from; nothing, where nothing's asked for.
export function picked(state: EditorState, name: string): Transaction | undefined {
  const now = asking(state);
  return now && state.tr.insertText(`${name} `, now.from, now.to);
}

// closed is the list closed, and kept closed for this @.
export const closed = (state: EditorState): Transaction => state.tr.setMeta(mentionKey, "close").setMeta("addToHistory", false);

// mentionPress is a key pressed in the box while something's asked for:
// the arrows (and ⌃N, ⌃P) move the list's cursor, ⏎ and ⇥ pick what it's
// on, Escape closes the list. True if the list took it: it doesn't when it
// has nothing to show, and a key held with ⌘ is never its (⌘⏎ sends).
export function mentionPress(view: EditorView, e: { key: string; shiftKey: boolean; metaKey: boolean; ctrlKey: boolean; altKey: boolean }, host: MentionHost | undefined): boolean {
  if (!host || !asking(view.state) || e.metaKey || e.altKey) return false;
  const k: MentionKey | undefined =
    e.key === "ArrowDown" || (e.ctrlKey && e.key === "n")
      ? "down"
      : e.key === "ArrowUp" || (e.ctrlKey && e.key === "p")
        ? "up"
        : e.ctrlKey || e.shiftKey
          ? undefined
          : e.key === "Enter" || e.key === "Tab"
            ? "pick"
            : e.key === "Escape"
              ? "close"
              : undefined;
  if (!k || !host.key(k)) return false;
  if (k === "close") view.dispatch(closed(view.state));
  return true;
}
