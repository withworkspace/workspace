import { EditorState, TextSelection } from "prosemirror-state";
import { describe, expect, it } from "vitest";
import { tidy } from "./compose";
import { parseMarkdown, saveMarkdown } from "./markdown";
import { asking, closed, mentionIn, mentionPlugin, picked } from "./mention";

// @ in a box that's written in (mention.ts): what reads as asking for
// something to name, when the list begins and ends, and what picking
// writes.

// box is a box holding md, the cursor at its end.
function box(md: string) {
  const parsed = parseMarkdown(md);
  const state = EditorState.create({ doc: parsed.doc, plugins: [mentionPlugin(() => undefined)] });
  return { parsed, state: state.apply(state.tr.setSelection(TextSelection.atEnd(state.doc))) };
}

// typed is text typed at the cursor, a character at a time.
function typed(state: EditorState, text: string): EditorState {
  for (const ch of text) state = state.apply(state.tr.insertText(ch));
  return state;
}

describe("what reads as asking", () => {
  it("is an @ that begins a word, and what's typed since", () => {
    expect(mentionIn("@")).toEqual({ at: 0, q: "" });
    expect(mentionIn("see @tok")).toEqual({ at: 4, q: "tok" });
    expect(mentionIn("(@tok")).toEqual({ at: 1, q: "tok" });
    expect(mentionIn("see @token cache")).toEqual({ at: 4, q: "token cache" });
    expect(mentionIn("@demo#12")).toEqual({ at: 0, q: "demo#12" });
  });

  it("isn't an @ inside a word: a commit, an address", () => {
    expect(mentionIn("demo@4f2a9c1")).toBeUndefined();
    expect(mentionIn("sam@example.com")).toBeUndefined();
    expect(mentionIn("@sam@example")).toBeUndefined();
  });

  it("isn't an @ with a space after it, or a sentence after it", () => {
    expect(mentionIn("meet @ noon")).toBeUndefined();
    expect(mentionIn("no at here")).toBeUndefined();
    expect(mentionIn(`@${"a long sentence that goes on ".repeat(2)}`)).toBeUndefined();
  });
});

describe("the list", () => {
  it("begins when @ is typed, and follows what's typed after it", () => {
    let { state } = box("See");
    expect(asking(state)).toBeUndefined();
    state = typed(state, " @");
    expect(asking(state)).toMatchObject({ q: "" });
    state = typed(state, "tok");
    expect(asking(state)).toMatchObject({ q: "tok" });
    // The @ is where it was: the list stays where it is.
    expect(asking(state)!.to - asking(state)!.from).toBe(4);
  });

  it("isn't opened by an @ that's already there", () => {
    const { state } = box("See @tok");
    expect(asking(state)).toBeUndefined();
    // Until more is typed after it.
    expect(asking(typed(state, "e"))).toMatchObject({ q: "toke" });
  });

  it("ends when the cursor leaves what's typed after the @", () => {
    let { state } = box("See");
    state = typed(state, " @tok");
    state = state.apply(state.tr.setSelection(TextSelection.create(state.doc, 2)));
    expect(asking(state)).toBeUndefined();
  });

  it("ends when what's typed stops reading as asking", () => {
    let { state } = box("");
    state = typed(state, "@ ");
    expect(asking(state)).toBeUndefined();
  });

  it("isn't opened in code", () => {
    const fenced = box("```\nx\n```");
    expect(asking(typed(fenced.state, "@tok"))).toBeUndefined();
    let { state } = box("See `x");
    // The cursor's in the code's mark, at its end.
    state = typed(state, "@tok");
    expect(asking(state)).toBeUndefined();
  });

  it("stays closed for an @ it was closed at, and opens for the next", () => {
    let { state } = box("");
    state = typed(state, "@tok");
    state = state.apply(closed(state));
    expect(asking(state)).toBeUndefined();
    state = typed(state, "en");
    expect(asking(state)).toBeUndefined();
    state = typed(state, " and @ca");
    expect(asking(state)).toMatchObject({ q: "ca" });
  });
});

describe("picking", () => {
  it("writes the name over the @ and what was typed, with a space to go on from", () => {
    const b = box("See");
    let state = typed(b.state, " @tok");
    state = state.apply(picked(state, "fix-token-refresh")!);
    expect(state.doc.textContent).toBe("See fix-token-refresh ");
    // What's handed back is the name as it's written by hand.
    expect(tidy(saveMarkdown(state.doc, b.parsed).text)).toBe("See fix-token-refresh ");
    expect(asking(state)).toBeUndefined();
    // The cursor's after the space.
    expect(state.selection.from).toBe(state.doc.content.size - 1);
  });

  it("writes a name that has markdown's own characters in it as it is", () => {
    const b = box("");
    let state = typed(b.state, "@main");
    state = state.apply(picked(state, "demo/internal/main_test.go:12")!);
    expect(state.doc.textContent).toBe("demo/internal/main_test.go:12 ");
    // Read again from what's handed back, it's the same name.
    expect(parseMarkdown(saveMarkdown(state.doc, b.parsed).text).doc.textContent.trim()).toBe("demo/internal/main_test.go:12");
  });

  it("writes nothing where nothing's asked for", () => {
    expect(picked(box("See @tok").state, "w4")).toBeUndefined();
  });
});
