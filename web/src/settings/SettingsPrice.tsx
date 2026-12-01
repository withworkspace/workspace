import { SettingsField } from "./SettingsField";
import css from "./SettingsPrice.module.css";

// A price: what a million tokens of each kind cost, in US dollars.
export interface Price {
  input: number;
  output: number;
  cacheWrite: number;
  cacheRead: number;
}

export type PricePart = keyof Price;

// The four, as the row says them.
export const priceParts: { part: PricePart; label: string }[] = [
  { part: "input", label: "In" },
  { part: "output", label: "Out" },
  { part: "cacheWrite", label: "Cache write" },
  { part: "cacheRead", label: "Cache read" },
];

// dollars is a price as it's typed: as few figures as it needs.
export const dollars = (n: number | undefined) => (n === undefined ? "" : String(Number(n.toFixed(4))));

type SettingsPriceProps = {
  // What it's at: null for none (priced as the harness says, or not).
  value: Price | null;
  label: string;
  // A part typed: its new price, nothing or more.
  onCommit: (part: PricePart, to: number) => void;
};

// SettingsPrice is a price as four fields, each kept as it's left.
export function SettingsPrice({ value, label, onCommit }: SettingsPriceProps) {
  return (
    <div className={css.price}>
      {priceParts.map(({ part, label: of }) => (
        <label key={part} className={css.part}>
          <span className={css.dollar} aria-hidden>
            $
          </span>
          <SettingsField
            value={dollars(value?.[part])}
            label={`${label}: ${of}, dollars a million tokens`}
            placeholder="none"
            short
            onCommit={(t) => {
              const to = Number(t.replace(/^\$/, ""));
              if (Number.isFinite(to) && to >= 0) onCommit(part, to);
            }}
          />
          <span className={css.of}>{of}</span>
        </label>
      ))}
    </div>
  );
}
