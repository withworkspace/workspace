import type { ActVerb, CapsuleDetail } from "../api";

type CapsulePR = NonNullable<CapsuleDetail["pr"]>;

// What a capsule's review offers to merge its pull request: what's offered
// (PullRequestMerge's), the act that does it, and why it can't be pressed
// here, where it can't.
export interface CapsuleMergeOffer {
  offer: "now" | "ready" | "on" | "queued";
  verb: Extract<ActVerb, "merge" | "merge-ready">;
  // Its base branch has a merge queue: merging it adds it to that.
  queue?: boolean;
  unavailable?: string;
}

// capsuleMergeOf is what merging a capsule's pull request offers on the
// capsule's review: what ws offers of it (now, once it can, stopping
// that, or taking it out of its base's merge queue), nothing while it has
// none open or there's work to put right on it. The review shows the capsule's commits, and merging merges the
// pull request's: where the capsule isn't at the commit GitHub has (its
// own commits not pushed, or the branch moved on GitHub), what would merge
// isn't what's shown, so it says so instead of merging.
export function capsuleMergeOf(pr: CapsulePR | undefined, head: string | undefined): CapsuleMergeOffer | undefined {
  if (!pr?.merge || pr.merged) return undefined;
  if (pr.merge === "on" || pr.merge === "queued") return { offer: pr.merge, verb: "merge-ready", queue: pr.queue };
  const apart = !!head && !!pr.head && head !== pr.head;
  return {
    offer: pr.merge,
    verb: pr.merge === "now" ? "merge" : "merge-ready",
    queue: pr.queue,
    unavailable: apart ? `Capsule is not at #${pr.number}'s commit on GitHub: what would merge is not what is shown here` : undefined,
  };
}
