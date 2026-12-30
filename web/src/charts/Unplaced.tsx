import { use } from "react";

import styles from "./Chart.module.css";
import { cutName, mostWords } from "./mapParts";
import { PaperContext } from "./paper";

/** More would make the page slow. The table has them all. */
const mostListed = 1000;

const count = (n: number) => n.toLocaleString("en");

/** The names that fit no country, besides those that a note says already. Nobody has to look for them in the rows. */
export function Unplaced({ names }: { names: readonly string[] }) {
  const isPaper = use(PaperContext) !== undefined;
  if (names.length === 0) {
    return null;
  }
  const most = isPaper ? mostWords : mostListed;
  const left = names.length - most;
  const text = `${names
    .slice(0, most)
    .map((name) => `"${isPaper ? cutName(name) : name}"`)
    .join(", ")}${left > 0 ? `, and ${count(left)} more, which the table has` : ""}`;
  return isPaper ? (
    <p>No country either: {text}.</p>
  ) : (
    <details className={styles.unplaced}>
      <summary>
        {names.length === 1
          ? "Show the other name that is not a country"
          : `Show the other ${count(names.length)} names that are not countries`}
      </summary>
      {/* It scrolls, which the keyboard has to do too. */}
      <p tabIndex={0} role="group" aria-label="Names that are not countries">
        {text}
      </p>
    </details>
  );
}
