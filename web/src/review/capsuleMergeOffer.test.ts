import { describe, expect, it } from "vitest";
import { capsuleMergeOf } from "./capsuleMergeOffer";

const pr = { number: 5, title: "Round tax to the penny", url: "https://example.com/5" };

describe("capsuleMergeOf", () => {
  it("offers nothing for a capsule with no pull request, one merged, or one with work to put right", () => {
    expect(capsuleMergeOf(undefined, "a1")).toBeUndefined();
    expect(capsuleMergeOf({ ...pr, merged: true }, "a1")).toBeUndefined();
    expect(capsuleMergeOf({ ...pr, head: "a1" }, "a1")).toBeUndefined();
  });

  it("merges one that's ready, at the commit the review shows", () => {
    expect(capsuleMergeOf({ ...pr, merge: "now", head: "a1" }, "a1")).toEqual({ offer: "now", verb: "merge", unavailable: undefined });
  });

  it("leaves one that's only waiting to merge by itself", () => {
    expect(capsuleMergeOf({ ...pr, merge: "ready", head: "a1" }, "a1")).toEqual({ offer: "ready", verb: "merge-ready", unavailable: undefined });
  });

  it("says why it won't merge a pull request the capsule isn't at", () => {
    const m = capsuleMergeOf({ ...pr, merge: "now", head: "b2" }, "a1");
    expect(m?.offer).toBe("now");
    expect(m?.unavailable).toMatch(/not at #5's commit/);
    expect(capsuleMergeOf({ ...pr, merge: "ready", head: "b2" }, "a1")?.unavailable).toBeTruthy();
  });

  it("merges where either commit isn't known yet", () => {
    expect(capsuleMergeOf({ ...pr, merge: "now" }, "a1")?.unavailable).toBeUndefined();
    expect(capsuleMergeOf({ ...pr, merge: "now", head: "b2" }, undefined)?.unavailable).toBeUndefined();
  });

  it("stops one left to merge by itself, whatever the capsule is at", () => {
    expect(capsuleMergeOf({ ...pr, merge: "on", head: "b2" }, "a1")).toEqual({ offer: "on", verb: "merge-ready" });
  });
});
