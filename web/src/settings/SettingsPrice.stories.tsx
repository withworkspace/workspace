import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { type Price, SettingsPrice } from "./SettingsPrice";

// A row of Settings › Agents › Prices: a model's list price, yours over
// it, and everything on a harness, unset.

const meta: Meta = { title: "Settings/SettingsPrice" };
export default meta;

const none: Price = { input: 0, output: 0, cacheWrite: 0, cacheRead: 0 };

function Editable({ at, label }: { at: Price | null; label: string }) {
  const [value, setValue] = useState(at);
  return <SettingsPrice value={value} label={label} onCommit={(part, to) => setValue({ ...(value ?? none), [part]: to })} />;
}

export const ListPrice: StoryObj = { render: () => <Editable label="claude-opus-5-5" at={{ input: 4, output: 20, cacheWrite: 8, cacheRead: 0.2 }} /> };
export const Small: StoryObj = { render: () => <Editable label="claude-haiku-5-5" at={{ input: 0.1, output: 0.5, cacheWrite: 0.2, cacheRead: 0.01 }} /> };
export const Unset: StoryObj = { render: () => <Editable label="Everything on cursor-acp" at={null} /> };
