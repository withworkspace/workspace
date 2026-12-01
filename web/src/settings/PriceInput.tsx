import type { ControlProps } from "./controlProps";
import { type Price, SettingsPrice } from "./SettingsPrice";

const none: Price = { input: 0, output: 0, cacheWrite: 0, cacheRead: 0 };

// asPrice is a setting's value as a price, or none.
export const asPrice = (v: unknown): Price | null => (v && typeof v === "object" ? { ...none, ...(v as Partial<Price>) } : null);

// PriceInput is a setting that's a price: a part typed sets the whole of
// it, the rest as they are (nothing, where it had none).
export function PriceInput({ s, set }: ControlProps) {
  const at = asPrice(s.value);
  return <SettingsPrice value={at} label={s.label} onCommit={(part, to) => void set({ ...(at ?? none), [part]: to })} />;
}
