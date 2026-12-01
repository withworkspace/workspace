import { rowWords, type SpendRow, tokensSaid } from "../spend/spend";
import { SpendFigure } from "../spend/SpendFigure";
import { MissionCrewBadge } from "./MissionCrewBadge";
import css from "./MissionSpendRows.module.css";

// MissionSpendRows is what's been spent on a mission, broken down: a row
// for each crew (by its badge, with the steps it worked on), then one
// for each of the rest (its orchestrator, checks, pull requests), each
// with the models it ran on and what it cost. A row's tokens are its
// title. It reads nothing.
export function MissionSpendRows({ rows }: { rows: SpendRow[] }) {
  return (
    <ul className={css.rows}>
      {rows.map((r) => (
        <li key={r.key} className={css.row} title={tokensSaid(r.tokens)}>
          <span className={css.who}>
            {r.crew ? <MissionCrewBadge id={r.who} /> : r.who}
            {r.steps.length > 0 && <span className={css.steps}>{r.steps.length > 1 ? `steps ${r.steps.join(", ")}` : `step ${r.steps[0]}`}</span>}
          </span>
          <span className={css.models}>{r.models.join(", ")}</span>
          <SpendFigure className={css.cost} words={rowWords(r)} estimated={r.estimated} note={r.priced && r.unpriced ? "and some not priced" : undefined} />
        </li>
      ))}
    </ul>
  );
}
