import { mostWords } from "./mapParts";
import styles from "./TreeFrame.module.css";
import type { TreeChart, TreePart } from "./treeModel";

/** Nobody can point at an area on paper, so those without their whole name are listed below. */
export function Unnamed({ chart, parts }: { chart: TreeChart; parts: readonly TreePart[] }) {
  const more = parts.length - mostWords;
  return parts.length === 0 ? null : (
    <p className={styles.unnamed}>
      Too small for a name:{" "}
      {parts
        .slice(0, mostWords)
        .map((part) => `${part.part.label ?? ""} ${chart.format.number(part.text)}`)
        .join("; ")}
      {more > 0 ? `; and ${String(more)} more, which the table has` : ""}.
    </p>
  );
}
