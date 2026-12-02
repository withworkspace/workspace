import { useState } from "react";
import { act, type ActVerb } from "../api";
import { PullRequestMerge } from "../reviews/PullRequestMerge";
import { humanError } from "../ui/strings";
import { toast } from "../ui/toast";
import type { CapsuleMergeOffer } from "./capsuleMergeOffer";

type Props = {
  slug: string;
  // The capsule's pull request, by name (api#46), and what merging it
  // offers (capsuleMergeOf).
  pr: string;
  offer: CapsuleMergeOffer;
  // Told once it's been asked, to read the mission again.
  onAsked?: () => void;
};

// CapsuleMerge is merging a capsule's pull request from the capsule's
// review, once it can be: asked of its mission, as its page asks (the
// step it's at has it merged, and the mission moves on when it has).
export function CapsuleMerge({ slug, pr, offer, onAsked }: Props) {
  const [busy, setBusy] = useState(false);
  const send = (verb: ActVerb) => {
    if (busy) return;
    setBusy(true);
    act(slug, verb, { pr })
      .then(
        (r) => {
          toast(r.message, { tone: "done" });
          onAsked?.();
        },
        (e: Error) => toast(humanError(e.message), { tone: "danger" }),
      )
      .finally(() => setBusy(false));
  };
  return <PullRequestMerge offer={offer.offer} queue={offer.queue} busy={busy} unavailable={offer.unavailable} onMerge={() => send(offer.verb)} onStop={() => send("merge-off")} />;
}
