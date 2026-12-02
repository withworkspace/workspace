import { type ReactNode, type Ref, useRef } from "react";
import { useOverlayPosition } from "react-aria";
import { createPortal } from "react-dom";
import type { Anchor } from "./FloatingCard";
import css from "./FloatingList.module.css";

// How far a list keeps from the window's edge, and from what it's under.
const edge = 12;
const under = 6;

// FloatingList is a list to pick from, drawn over the page by something
// that isn't a button it opened from: the place in a text box where
// what's typed asks for it (anchor: the @ of a name being asked for). It
// goes under the anchor, or over it where there's no room below, kept on
// screen, and is placed again as what's in it changes its height.
//
// It never takes the keys: they stay where they're typed, and whoever
// draws it moves its cursor and picks (a press in it leaves the focus
// where it was). What's in it is rows that say which is chosen
// (role="option", aria-selected), in sections or not. list is the element
// that scrolls, for a row to be brought into view.
export function FloatingList({ id, anchor, "aria-label": label, list, children }: { id: string; anchor: Anchor; "aria-label": string; list?: Ref<HTMLDivElement>; children: ReactNode }) {
  const panel = useRef<HTMLDivElement>(null);
  // react-aria is given an element to watch: the anchor where it's one,
  // the page where it isn't. What it places by is the rectangle below.
  const target = useRef<Element>(document.documentElement);
  target.current = anchor instanceof Element ? anchor : document.documentElement;
  const { overlayProps } = useOverlayPosition({
    targetRef: target,
    overlayRef: panel,
    isOpen: true,
    placement: "bottom start",
    offset: under,
    containerPadding: edge,
    shouldFlip: true,
    getTargetRect: () => {
      if (!anchor.isConnected) return null;
      const at = anchor.getBoundingClientRect();
      return new DOMRect(at.left, at.top, at.right - at.left, at.bottom - at.top);
    },
  });
  return createPortal(
    <div
      {...overlayProps}
      ref={panel}
      className={css.panel}
      // A dialog makes the rest of the page inert, and closes on a press
      // outside it: not for the list of a box that's in it.
      data-react-aria-top-layer=""
      onMouseDown={(e) => e.preventDefault()}
    >
      <div id={id} ref={list} className={css.list} role="listbox" aria-label={label}>
        {children}
      </div>
    </div>,
    document.body,
  );
}
