import { Copyable } from "../../ui/Copyable";
import css from "./MissionVerifyCommand.module.css";

// MissionVerifyCommand is a command a bundle names, to copy: how to try
// it yourself, or what made a file that shows a check. Copy is what
// copying it gives, where that's more than it shows (cd'ing first).
export function MissionVerifyCommand({ text, copy, title }: { text: string; copy?: string; title?: string }) {
  return (
    <Copyable text={copy ?? text} className={css.command} title={title ?? "Copy command"}>
      {text}
    </Copyable>
  );
}
