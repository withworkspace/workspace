import { cx } from "../ui/cx";
import css from "./SpendFigure.module.css";

// SpendFigure is what something's cost, said small: the figure (a cost,
// or why there's none: "No price", "Not counted"), marked est. where
// some of it is ws's estimate, with a quieter note after it ("at list
// price"). Its title is what's under it: the tokens. Dim, it's quiet
// beside what matters more (a reply box's Send). It reads nothing.
export function SpendFigure({ words, estimated, note, title, dim, className }: { words: string; estimated?: boolean; note?: string; title?: string; dim?: boolean; className?: string }) {
  return (
    <span className={cx(css.figure, dim && css.dim, className)} title={title}>
      <span className={css.words}>{words}</span>
      {estimated && <span className={css.est}>est.</span>}
      {note && <span className={css.note}>{note}</span>}
    </span>
  );
}
