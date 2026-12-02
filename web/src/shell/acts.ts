import { type ActVerb, type FocusPin, prAPI, type Workspace } from "../api";
import type { IconName } from "../ui/Icon";
import { onGitHub, remoteOf } from "../refs/refs";
import { crewStatus } from "../ui/statusOf";
import { type Item, missionDo } from "./find";
import { useMergeOffers } from "../reviews/mergeOffers";

// What can be done to one of ws's own things, from Find: on the thing's
// own page (Here), or from its row anywhere (⌘K on it). Never in the list
// at large: a conversation's Resolve is under that conversation, not one
// row per conversation among everything else.

// Subject is a thing of ws's own that has things to do to it, by the id
// its row has in Find (mission:slug, talk:id, artifact:id, pr:repo#n).
export type Subject =
  | { kind: "mission"; slug: string }
  | { kind: "talk"; id: string }
  | { kind: "artifact"; id: string }
  | { kind: "pr"; repo: string; number: number }
  | { kind: "settings"; section: string };

// subjectOf is the thing a row of Find is, if it has things to do to it.
export function subjectOf(id: string | undefined): Subject | undefined {
  if (!id) return undefined;
  const i = id.indexOf(":");
  const kind = id.slice(0, i);
  const rest = id.slice(i + 1);
  if (!rest) return undefined;
  switch (kind) {
    case "mission":
      return { kind: "mission", slug: rest };
    case "talk":
      return { kind: "talk", id: rest };
    case "artifact":
      return { kind: "artifact", id: rest };
    case "settings":
      return { kind: "settings", section: rest };
    case "pr": {
      const m = /^([\w.-]+)#(\d+)$/.exec(rest);
      return m ? { kind: "pr", repo: m[1], number: Number(m[2]) } : undefined;
    }
  }
  return undefined;
}

// WsDoing is something ws does to one of its things, from Find, that isn't
// a mission's act: a conversation resolved or reopened, an artifact
// restored, a pull request docked, any of them pinned or unpinned (by
// the name ws writes it with).
export type WsDoing =
  | { talk: string; status: "open" | "resolved" }
  | { restore: string }
  | { dock: string }
  | { merge: string; when: "now" | "ready" | "off"; head?: string }
  | { pin: string }
  | { unpin: string };

const row = (id: string, title: string, icon: IconName, more: Partial<Item>): Item => ({ id: `act:${id}`, group: "do", kind: "Do", title, icon, score: 0, ...more });

// pinActs is keeping a thing in your focus, in the sidebar, or taking it
// out: Unpin it for what's pinned, Pin it for what isn't. What's come to
// an end (a mission landed or archived, a conversation resolved, an
// artifact discarded) isn't offered a pin: it would leave your focus at
// once (ops/focus.go). Nothing, from a daemon that keeps no pins.
function pinActs(name: string, w: Workspace, ended: boolean): Item[] {
  const pins = w.focus as FocusPin[] | undefined;
  if (!pins) return [];
  if (pins.some((p) => p.name === name)) return [row(`unpin:${name}`, "Unpin", "pin", { hint: "remove from Focus", doing: { ws: { unpin: name } } })];
  return ended ? [] : [row(`pin:${name}`, "Pin", "pin", { hint: "add to Focus", doing: { ws: { pin: name } } })];
}

// A mission that's ended: there's nothing in it to focus on.
const over = new Set(["landed", "answered", "handed-on", "dropped", "archived"]);

// actsFor is what can be done to a thing of ws's own, as it stands now:
// the first what it asks of you, if it asks; then what changes it; then
// where else it's read; and last, pinning it. Nothing, for a thing the
// workspace doesn't hold.
export function actsFor(s: Subject, w: Workspace): Item[] {
  switch (s.kind) {
    case "settings":
      // A section of Settings is a place: what's done there, from Find,
      // is what the section itself offers.
      return s.section === "repos" ? [row("add-repo", "Add a repo from GitHub", "plus", { hint: "yours, or the team's", to: "/settings/repos?add=1" })] : [];
    case "mission": {
      const m = w.missions.find((x) => x.slug === s.slug);
      if (!m) return [];
      const out: Item[] = [];
      const asked = missionDo(m);
      if (asked) out.push({ ...asked, id: `act:headline:${m.slug}` });
      const has = (v: ActVerb) => asked?.doing && "act" in asked.doing && asked.doing.act === v;
      const verb = (v: ActVerb, title: string, icon: IconName, hint?: string) => !has(v) && out.push(row(`${v}:${m.slug}`, title, icon, { hint, doing: { act: v, slug: m.slug } }));
      if (m.state === "parked") verb("unpark", "Unpark", "play", "back to work");
      else if (m.state !== "archived" && m.state !== "briefing") verb("park", "Park", "pause", "set aside");
      for (const c of m.crew.filter((c) => crewStatus(c).live))
        out.push(row(`stop:${m.slug}/${c.id}`, `Stop ${c.id}`, "stop", { hint: [c.harness, c.capsule].filter(Boolean).join(" · "), doing: { act: "stop", slug: m.slug, crew: c.id } }));
      if (m.state === "archived") verb("unarchive", "Unarchive", "rotate", "restore");
      else verb("archive", "Archive", "archive", "burns capsules");
      out.push(row(`brief:${m.slug}`, "Open brief", "flag", { hint: "plan", to: `/missions/${encodeURIComponent(m.slug)}?tab=brief` }));
      out.push(...pinActs(m.slug, w, over.has(m.state)));
      return out;
    }
    case "talk": {
      const t = w.conversations.find((x) => x.id === s.id);
      if (!t) return [];
      const out: Item[] = [];
      if (t.status === "resolved") out.push(row(`reopen:${t.id}`, "Reopen", "rotate", { doing: { ws: { talk: t.id, status: "open" } } }));
      else out.push(row(`resolve:${t.id}`, "Resolve", "check-circle", { hint: "close done", doing: { ws: { talk: t.id, status: "resolved" } } }));
      if (t.became) out.push(row(`became:${t.id}`, "Open mission", "flag", { to: `/missions/${encodeURIComponent(t.became)}` }));
      const pr = t.pr && /^([\w.-]+)#(\d+)$/.exec(t.pr);
      if (pr) out.push(row(`pr:${t.id}`, `Open pull request ${t.pr}`, "pr", { to: `/reviews/${encodeURIComponent(pr[1])}/${pr[2]}` }));
      out.push(...pinActs(t.id, w, t.status === "resolved"));
      return out;
    }
    case "artifact": {
      const a = w.artifacts?.find((x) => x.id === s.id);
      if (!a) return [];
      const out: Item[] = [];
      if (a.status === "discarded") out.push(row(`restore:${a.id}`, "Restore", "rotate", { doing: { ws: { restore: a.id } } }));
      if (a.versions > 1) out.push(row(`compare:${a.id}`, "Compare versions", "layers", { to: `/artifacts/${encodeURIComponent(a.id)}/compare` }));
      out.push(...pinActs(a.id, w, a.status === "discarded"));
      return out;
    }
    case "pr": {
      const out: Item[] = [];
      // Merging it, as the page that showed it last read it: Find knows
      // it only by its name. A stack's is asked of its top.
      const m = useMergeOffers.getState()[`${s.repo}#${s.number}`];
      if (m) {
        const api = prAPI(m.repo, m.number);
        // Where its base has a merge queue, merging it is adding it to that.
        const queues = m.queue && !m.stack;
        if (m.offer === "now") out.push(row(`merge:${s.repo}#${s.number}`, m.stack ? "Merge stack" : queues ? "Add to merge queue" : "Merge", "merge", { hint: m.layers ? `all ${m.layers} layers, on GitHub` : queues ? "merges in turn, on GitHub" : "on GitHub", doing: { ws: { merge: api, when: "now", head: m.head } } }));
        if (m.offer === "ready") out.push(row(`merge-ready:${s.repo}#${s.number}`, "Merge when ready", "merge", { hint: queues ? "joins merge queue once checks and reviews pass" : "once checks and reviews pass", doing: { ws: { merge: api, when: "ready", head: m.head } } }));
        if (m.offer === "queued") out.push(row(`merge-off:${s.repo}#${s.number}`, "Leave merge queue", "merge", { hint: "in merge queue", doing: { ws: { merge: api, when: "off" } } }));
        if (m.offer === "on") out.push(row(`merge-off:${s.repo}#${s.number}`, "Cancel auto-merge", "merge", { hint: "auto-merge is on", doing: { ws: { merge: api, when: "off" } } }));
      }
      out.push(row(`dock:${s.repo}#${s.number}`, "Dock here", "branch", { hint: "check out in a capsule", doing: { ws: { dock: prAPI(s.repo, s.number) } } }));
      if (onGitHub(w, s.repo)) out.push(row(`github:${s.repo}#${s.number}`, "Open on GitHub", "external", { to: `https://github.com/${remoteOf(w, s.repo)}/pull/${s.number}` }));
      out.push(...pinActs(`${s.repo}#${s.number}`, w, false));
      return out;
    }
  }
}
