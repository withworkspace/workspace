import { cx } from "../ui/cx";
import { textClass } from "../ui/Text";
import { argsSaid } from "./runRows";
import css from "./RunArgs.module.css";

// RunArgs is the args a task's run was asked for with (ws run test --
// -run TestFoo), beside its name: after --, each quoted as the shell
// reads it, as they'd be typed to ask for it again. Long ones are cut,
// in full on hover. A run with none draws nothing.
export function RunArgs({ args, className }: { args?: string[]; className?: string }) {
  if (!args?.length) return null;
  const said = argsSaid(args);
  return (
    <span className={cx(textClass("mono"), css.args, className)} title={`Run with args: ${said}`}>
      <span className={css.dashes}>--</span> {said}
    </span>
  );
}
