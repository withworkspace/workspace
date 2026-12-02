import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { FindRow } from "../shell/Palette/FindRow";
import { FindSection } from "../shell/Palette/FindSection";
import { FindTitle } from "../shell/Palette/FindTitle";
import { files, missions, pulls, type SampleRow } from "../shell/Palette/samples";
import { titleParts } from "../shell/Palette/title";
import { FloatingList } from "./FloatingList";
import { Text } from "./Text";

// A list to pick from, by where it's asked for: under the place in the
// words that asks (the @ of a name), over it at the window's foot, and
// what it says with nothing in it. Its rows here are Find's, as the list
// a box opens on @ draws them (shell/Mention); the second has the cursor.

const meta: Meta = { title: "Components/FloatingList" };
export default meta;

const row = (r: SampleRow, on: boolean) => (
  <FindRow key={r.id} id={`floating-${r.id}`} on={on} mark={r.mark} title={<FindTitle parts={titleParts(r.title, r.at ?? [], r.path)} path={r.path} />} hint={r.hint} notes={r.notes} tone={r.tone} kind={r.kind} />
);

// A list held open by the @ in some words, for a story to show where it goes.
function Open({ empty, style }: { empty?: boolean; style?: React.CSSProperties }) {
  const [el, setEl] = useState<HTMLElement | null>(null);
  return (
    <p style={{ margin: 0, ...style }}>
      <Text dim>Replaced by </Text>
      <span ref={setEl}>@inv</span>
      {el && (
        <FloatingList id="floating-story" anchor={el} aria-label="Name something">
          {empty ? (
            <p style={{ margin: 0, padding: "8px 10px 6px", color: "var(--dim)", fontSize: "var(--text-sm)" }}>Nothing to name matches “inv”.</p>
          ) : (
            <>
              <FindSection label="Missions" title="Missions">
                {missions.map((r, i) => row(r, i === 1))}
              </FindSection>
              <FindSection label="Pull requests" title="Pull requests">
                {pulls.map((r) => row(r, false))}
              </FindSection>
              <FindSection label="Files" title="Files">
                {files.map((r) => row(r, false))}
              </FindSection>
            </>
          )}
        </FloatingList>
      )}
    </p>
  );
}

export const Under: StoryObj = {
  render: () => (
    <div className="page" style={{ minHeight: 380 }}>
      <Open />
    </div>
  ),
};

export const Over: StoryObj = {
  render: () => (
    <div className="page" style={{ minHeight: "calc(100vh - 40px)", display: "flex", alignItems: "flex-end" }}>
      <Open />
    </div>
  ),
};

export const Empty: StoryObj = {
  render: () => (
    <div className="page" style={{ minHeight: 120 }}>
      <Open empty />
    </div>
  ),
};
