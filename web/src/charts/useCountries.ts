import { useEffect, useState } from "react";

import type { Countries } from "./countries";

let known: Countries | undefined;

/**
 * The countries of a map of regions, with their shapes and names, once they are loaded. Other charts never ask for them.
 * Those that were loaded before are there at once: printing from the menu of the browser cannot wait.
 */
export function useCountries(isNeeded: boolean): { countries: Countries | undefined; failed: boolean } {
  const [countries, setCountries] = useState(known);
  const [failed, setFailed] = useState(false);
  const isMissing = isNeeded && countries === undefined;
  useEffect(() => {
    if (!isMissing) {
      return;
    }
    let isGone = false;
    const load = async () => {
      known ??= (await import("./countries")).allCountries();
      return known;
    };
    load().then(
      (found) => {
        if (!isGone) {
          setCountries(found);
        }
      },
      () => {
        if (!isGone) {
          setFailed(true);
        }
      },
    );
    return () => {
      isGone = true;
    };
  }, [isMissing]);
  return { countries, failed };
}
