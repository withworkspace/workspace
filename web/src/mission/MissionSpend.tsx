import { Link } from "react-router";
import { Button } from "../ui/Button";
import { Popover } from "../ui/Popover";
import { textClass } from "../ui/Text";
import { type Figure, figureWords, type SpendRow, tokensSaid } from "../spend/spend";
import { SpendFigure } from "../spend/SpendFigure";
import { MissionSpendRows } from "./MissionSpendRows";
import css from "./MissionSpend.module.css";

// MissionSpend is what a mission's cost so far, among what's known of it:
// the figure (at list price where every price is ws's), which opens what
// it's made of: a row for each crew and for the rest, then what isn't in
// it, said plainly (what's estimated, what has no price, crew whose
// spending can't be counted). It reads nothing; open from the first is
// for a picture of it.
export function MissionSpend({ figure: f, rows, open }: { figure: Figure; rows: SpendRow[]; open?: boolean }) {
  const words = figureWords(f);
  return (
    <Popover
      aria-label="What it's cost"
      placement="bottom start"
      defaultOpen={open}
      trigger={
        <Button variant="link" title={`${tokensSaid(f.tokens)}. Open for each crew`}>
          <SpendFigure words={words} estimated={f.estimated} note={f.priced && f.list ? "at list price" : undefined} />
        </Button>
      }
    >
      <div className={css.card}>
        <div className={css.head}>
          <span>{f.priced ? "Cost so far" : "Spent so far"}</span>
          <SpendFigure words={words} estimated={f.estimated} />
        </div>
        {rows.length > 0 && <MissionSpendRows rows={rows} />}
        {(f.estimated || f.unpriced.length > 0 || f.notCounted.length > 0 || (f.priced && f.list)) && (
          <ul className={css.notes}>
            {f.priced && f.list && (
              <li>
                At list prices.{" "}
                <Link to="/settings/agents#prices" className={textClass("link")}>
                  Set your own
                </Link>
                , for a subscription, say.
              </li>
            )}
            {f.estimated && <li>est.: the agent doesn't say what it spends, so it's counted from what it sent and wrote.</li>}
            {f.unpriced.length > 0 && (
              <li>
                No price for {f.unpriced.join(", ")}: its tokens aren't in the total.{" "}
                <Link to="/settings/agents#prices" className={textClass("link")}>
                  Set one
                </Link>
              </li>
            )}
            {f.notCounted.length > 0 && <li>Not counted: {f.notCounted.join(", ")}, in a terminal ws can't read.</li>}
          </ul>
        )}
      </div>
    </Popover>
  );
}
