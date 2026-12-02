import type { ReactNode } from "react";
import css from "./MentionNote.module.css";

// MentionNote is what the list a box opens on @ says with no rows in it:
// what to type, that it's looking, or that nothing has that name.
export function MentionNote({ children }: { children: ReactNode }) {
  return <p className={css.note}>{children}</p>;
}
