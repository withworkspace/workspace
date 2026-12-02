import { useEffect, useState } from "react";
import { around, type Here, keptAround, type Near } from "./here";

// useAround is what's one link from where you are (here.ts: GET
// /api/around), for Find's window before anything's typed, and for the
// list a box opens on @: as last answered for it, at once, then as the
// records stand, then as they are once read again. A place in Settings
// has nothing linked; what can't be asked is said by saying nothing.
export function useAround(here: Here | undefined): Near[] {
  const [near, setNear] = useState<Near[]>(() => (here ? keptAround(here) : []));
  const hereKey = here && `${here.scope ?? ""}\n${here.ref}`;
  useEffect(() => {
    if (!here || here.id.startsWith("settings:")) return;
    const drop = new AbortController();
    around(here, false, drop.signal)
      .then(setNear)
      .then(() => around(here, true, drop.signal))
      .then(setNear, () => undefined);
    return () => drop.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hereKey]);
  return near;
}
