import { describe, expect, it } from "vitest";
import type { Workspace } from "../api";
import { findRefs, type Known, type Named, refKey } from "../refs/refs";
import { type Found, type FoundGroup, type Item, localItems, rank } from "./find";
import { nearItems, type Near } from "./here";
import { mentionAsks, mentionGroups, mentionName, mentionOf, mentions } from "./mention";
import { recentItems } from "./recent";

// The list a box opens on @ (mention.ts): what of Find's is offered, in
// what order and how many, and that what picking a row writes is read
// back as that row's thing.

const workspace = {
  name: "test",
  root: "/work/ws",
  missions: [
    { slug: "fix-token-refresh", title: "Fix token refresh", state: "active", created: "", updated: "", headline: { group: "working", kind: "", label: "working", text: "", action: {} }, capsules: [{ repo: "demo", name: "token-cache" }], crew: [{ id: "c1", harness: "claude" }] },
    { slug: "token-audit", title: "Audit the token store", state: "active", created: "", updated: "", headline: { group: "working", kind: "", label: "working", text: "", action: {} }, capsules: [], crew: [] },
  ],
  conversations: [{ id: "w4", title: "Why do tokens expire early?", opening: "why", status: "open", at: "", updated: "" }],
  pages: [{ id: "p3", title: "Token cache notes", updated: "" }],
  artifacts: [{ id: "a2", title: "Token lifetimes", status: "live", versions: 1 }],
  spaces: [{ repo: "records", folder: "docs" }],
} as unknown as Workspace;

const issue: Named = { plugin: "jira", what: "issue", prefixes: ["RAM-"], title: "Jira issue" };

const known: Known = {
  repos: new Map([
    ["demo", new Set(["internal/token.go", "internal/token_test.go", "cmd/token/main.go", "docs/tokens.md", "main.go"])],
    ["records", new Set(["docs/token-design.md"])],
  ]),
  capsules: new Map([["demo", ["token-cache"]]]),
  missions: ["fix-token-refresh", "token-audit"],
  pages: ["p3"],
  talks: ["w4"],
  artifacts: ["a2"],
  things: [issue],
};

const local = localItems(workspace);

const file = (path: string, more: Partial<Found> = {}): Found => ({ kind: "file", ref: `demo/${path}`, title: `demo/${path}`, score: 60, repo: "demo", worktree: ".ground", path, ...more });
const pull = (number: number, title: string): Found => ({ kind: "pr", ref: `demo#${number}`, title, score: 30, repo: "demo", number, author: "sam", state: "needs-review" });
const doc: Found = { kind: "document", ref: "records:docs/token-design.md", title: "Token design", score: 20, repo: "records", worktree: ".ground", path: "docs/token-design.md", anchor: "lifetimes" };
const thing: Found = { kind: "said", ref: "RAM-12", title: "Tokens expire early", score: 25, thing: "thing", what: "Jira issue", card: { kind: "thing", plugin: "jira", what: "issue", id: "RAM-12" }, to: "/x/jira/issue/RAM-12" };
const turn: Found = { kind: "said", ref: "w4", title: "Why do tokens expire early?", score: 50, thing: "talk", place: "turn", anchor: "2" };
const decision: Found = { kind: "said", ref: "d1", scope: "fix-token-refresh", title: "Keep tokens for a day", score: 45, thing: "decision", place: "decision" };

const found: FoundGroup[] = [
  { kind: "pulls", results: [pull(12, "Token refresh retries")] },
  { kind: "capsules", results: [{ kind: "capsule", ref: "demo/token-cache", title: "demo/token-cache", score: 70, repo: "demo", worktree: "token-cache" }] },
  { kind: "files", results: ["internal/token.go", "internal/token_test.go", "cmd/token/main.go", "docs/tokens.md"].map((p) => file(p)), more: 30 },
  { kind: "documents", results: [doc] },
  { kind: "said", results: [turn, decision, thing], more: 9 },
];

const groups = (b: ReturnType<typeof mentions>) => b.sections.map((s) => s.group);
const section = (b: ReturnType<typeof mentions>, group: string) => b.sections.find((s) => s.group === group);

describe("what's offered", () => {
  const built = mentions({ q: "token", local, found, known, spaces: workspace.spaces });

  it("is what has a name to write, and nothing else", () => {
    expect(built.rows.length).toBeGreaterThan(0);
    for (const it of built.rows) expect(mentionName(it), it.id).toBeTruthy();
    const ids = built.rows.map((it) => it.id.slice(0, it.id.indexOf(":")));
    // Never something to do, a place, a crew or a capsule; nor what ws
    // records found by what it says, but for a plugin's thing.
    for (const never of ["do", "place", "crew", "capsule", "said", "here"]) expect(ids).not.toContain(never);
    expect(ids).toContain("thing");
  });

  it("is in the list's order, files last", () => {
    expect(groups(built)).toEqual(["best", ...mentionGroups.map((g) => g.group)]);
    expect(section(built, "said")?.title).toBe("From plugins");
  });

  it("keeps each kind to its room, and says how many more matched", () => {
    const room = mentionGroups.find((g) => g.group === "files")!.room;
    const files = section(built, "files")!;
    expect(files.items.length).toBe(room);
    expect(files.more).toBe(30 + (4 - room));
    // How many more of a plugin's things there are isn't known: the
    // server's count is of everything ws records.
    expect(section(built, "said")?.more).toBe(0);
  });

  it("has a mission as its best line over a file that matches a little better", () => {
    // Find's weights (find.ts): things with names over files.
    const top = Math.max(...rank(local, "token").filter((it) => it.group === "missions").map((it) => it.score));
    const b = mentions({ q: "token", local, found: [{ kind: "files", results: [file("token", { score: top + 5 })] }], known });
    expect(section(b, "best")?.items[0].id).toMatch(/^mission:/);
    expect(groups(b).at(-1)).toBe("files");
  });

  it("offers a document found by its path as the document", () => {
    const asFile = file("docs/token-design.md", { repo: "records", ref: "records/docs/token-design.md", title: "records/docs/token-design.md", score: 200, doc: "Token design" });
    const b = mentions({ q: "token design", local: [], found: [{ kind: "files", results: [asFile] }, { kind: "documents", results: [doc] }], known });
    expect(b.rows.map((it) => [it.kind, it.title, mentionName(it)])).toEqual([["Document", "Token design", "records/docs/token-design.md"]]);
  });

  it("offers a document found by what it says once, not again as its file", () => {
    const b = mentions({ q: "token", local, found: [{ kind: "documents", results: [doc] }, { kind: "files", results: [file("docs/token-design.md", { repo: "records", ref: "records/docs/token-design.md", title: "records/docs/token-design.md" }), file("internal/token.go")] }], known });
    expect(b.rows.map(mentionName).filter((n) => n === "records/docs/token-design.md")).toHaveLength(1);
    expect(section(b, "files")?.items.map(mentionName)).toEqual(["demo/internal/token.go"]);
  });

  it("offers what's typed read as a name outright", () => {
    const b = mentions({ q: "demo#12", local, found: [{ kind: "ref", results: [pull(12, "Token refresh retries")] }], known });
    expect(b.rows.map(mentionName)).toEqual(["demo#12"]);
    // A plugin's thing by its name, whether or not ws was told of it.
    expect(mentions({ q: "RAM-40", local, found: [], known }).rows.map(mentionName)).toEqual(["RAM-40"]);
  });

  it("doesn't offer a capsule what's typed names", () => {
    const b = mentions({ q: "demo/token-cache", local, found: [{ kind: "ref", results: [{ kind: "capsule", ref: "demo/token-cache", title: "demo/token-cache", score: 100, repo: "demo", worktree: "token-cache" }] }], known });
    expect(b.rows.map((it) => it.id).filter((id) => id.startsWith("capsule:"))).toEqual([]);
  });
});

describe("before anything's typed", () => {
  const near = [
    { kind: "said", ref: "w4", title: "Why do tokens expire early?", score: 0, thing: "talk", how: "from", out: true },
    { kind: "said", ref: "d1", scope: "fix-token-refresh", title: "Keep tokens for a day", score: 0, thing: "decision", place: "decision", how: "in" },
    { ...thing, how: "about", out: true },
  ] as Near[];
  const here = { ref: "fix-token-refresh", id: "mission:fix-token-refresh", title: "Fix token refresh" };
  const linked = nearItems(near, here, local, workspace.spaces);
  const recent = recentItems(
    [
      { id: "mission:fix-token-refresh", group: "missions", kind: "Mission", title: "Fix token refresh", to: "/missions/fix-token-refresh", at: 3 },
      { id: "page:p3", group: "pages", kind: "Page", title: "Token cache notes", to: "/documents/local/p3", at: 2 },
      { id: "file:demo/main.go", group: "files", kind: "File", title: "demo/main.go", to: "/files/demo/.ground/main.go", at: 1 },
      { id: "pr:demo#12", group: "pulls", kind: "Pull request", title: "Token refresh retries", hint: "demo#12 · sam", to: "/reviews/demo/12", at: 0 },
    ],
    local,
  );
  const built = mentions({ q: "", local, found: [], linked, recent, at: here.id, known });

  it("offers what's one link from where you are, then where you've been", () => {
    expect(groups(built)).toEqual(["linked", "recent"]);
    // The decision has no name of its own; the mission is where you are.
    expect(section(built, "linked")?.items.map(mentionName)).toEqual(["w4", "RAM-12"]);
    expect(section(built, "recent")?.items.map(mentionName)).toEqual(["p3", "demo/main.go", "demo#12"]);
  });

  it("asks the server nothing", () => {
    expect(mentionAsks("")).toBeUndefined();
    expect(mentionAsks("  ")).toBeUndefined();
    expect(mentionAsks("tok")?.kinds).toEqual(["ref", "pulls", "files", "documents", "said"]);
  });
});

describe("what picking writes", () => {
  // Every kind of row the list offers, as Find makes each.
  const all = [
    ...mentions({ q: "token", local, found, known, spaces: workspace.spaces }).rows,
    ...mentions({ q: "main", local, found: [{ kind: "ref", results: [file("main.go", { line: 3, endLine: 9 })] }], known }).rows,
    ...mentions({ q: "token", local, found: [{ kind: "files", results: [file("internal/token.go", { worktree: "token-cache", ref: "demo/token-cache:internal/token.go", title: "demo/token-cache:internal/token.go" }), { kind: "dir", ref: "demo/internal/", title: "demo/internal/", score: 10, repo: "demo", worktree: ".ground", path: "internal" }] }], known }).rows,
  ];
  const kinds = new Set(all.map((it) => mentionOf(it)!.kind));

  it("covers every kind that's offered", () => {
    expect([...kinds].sort()).toEqual(["artifact", "dir", "file", "mission", "page", "pr", "talk", "thing"]);
  });

  it("is read back, in the words it's written among, as the row's thing", () => {
    for (const it of all) {
      const name = mentionName(it)!;
      const text = `Look at ${name} first.`;
      const read = findRefs(text, known);
      expect(read.map((f) => text.slice(f.from, f.to)), it.id).toEqual([name]);
      expect(refKey(read[0].ref), it.id).toBe(refKey(mentionOf(it)!));
    }
  });

  it("writes a document as its file's name", () => {
    const it = all.find((x: Item) => x.id.startsWith("document:"))!;
    expect(mentionName(it)).toBe("records/docs/token-design.md");
  });
});
