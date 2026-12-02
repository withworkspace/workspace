import { Button } from "../ui/Button";
import { Icon } from "../ui/Icon";
import { Spinner } from "../ui/Spinner";
import { cx } from "../ui/cx";
import css from "./PullRequestMerge.module.css";

type Props = {
  // What's offered: merging it now; leaving it to merge by itself once it
  // can; set to, stopping that; or, in its base's merge queue, taking it
  // out.
  offer: "now" | "ready" | "on" | "queued";
  // Its base branch has a merge queue: merging it adds it to the queue,
  // which merges it in its turn, and the button says so.
  queue?: boolean;
  // A stack, which merges whole: said on the button.
  stack?: boolean;
  // It's being asked: the button waits.
  busy?: boolean;
  // Why it can't be merged from here, though it could be: said when it's
  // pointed at or pressed.
  unavailable?: string;
  // Accented: the one thing the place it's in asks of you.
  primary?: boolean;
  className?: string;
  onMerge: () => void;
  onStop?: () => void;
};

// PullRequestMerge is merging a pull request of yours from ws: a stack
// whole, never in part. Ready, it merges; held only by what's to be waited
// for (its checks, a review, its base's rules), it can be left to merge by
// itself once it can; and left to, it says so, with the way to stop it.
// Where its base has a merge queue, merging it is adding it to the queue,
// and one that's in it says so, with the way out.
export function PullRequestMerge({ offer, queue, stack, busy, unavailable, primary, className, onMerge, onStop }: Props) {
  const what = stack ? "stack" : "";
  if (offer === "queued") {
    return (
      <span className={cx(css.merge, className)}>
        <span className={css.set} title="Merges in turn, once queue checks pass">
          <Icon name="merge" size={13} /> In merge queue
        </span>
        {onStop && (
          <Button variant="ghost" size="small" disabled={busy} onClick={onStop} title="Leave merge queue">
            Leave
          </Button>
        )}
      </span>
    );
  }
  if (offer === "on") {
    return (
      <span className={cx(css.merge, className)}>
        <span className={css.set} title={queue ? "Joins merge queue once checks and reviews pass" : "Auto-merge is on: merges once checks and reviews pass"}>
          <Icon name="merge" size={13} /> Merges when ready
        </span>
        {onStop && (
          <Button variant="ghost" size="small" disabled={busy} onClick={onStop} title="Cancel auto-merge">
            Cancel
          </Button>
        )}
      </span>
    );
  }
  const ready = offer === "ready";
  let title = stack ? "Merge whole stack on GitHub" : "Merge on GitHub";
  if (ready) title = queue ? "Join merge queue once checks and reviews pass" : "Merge once checks and reviews pass";
  else if (queue && !stack) title = "Add to merge queue on GitHub";
  return (
    <span className={cx(css.merge, className)}>
      <Button
        variant={primary && !ready ? "primary" : undefined}
        size="small"
        disabled={busy}
        unavailable={unavailable}
        onClick={onMerge}
        title={title}
      >
        {busy ? <Spinner size={12} /> : <Icon name="merge" size={13} />}{" "}
        {ready ? "Merge when ready" : what ? `Merge ${what}` : queue ? "Add to merge queue" : "Merge"}
      </Button>
    </span>
  );
}
