import { Link, useSearchParams } from "react-router";

import { withFacet } from "./library";
import styles from "./Tags.module.css";

/** A line has room for so many. */
const most = 3;

/** The tags of something in a list. Pressing one narrows the list to it. */
export function Tags({ tags }: { tags: readonly string[] }) {
  const [address] = useSearchParams();
  return tags.length > 0 && (
    <span className={styles.tags}>
      {tags.slice(0, most).map((tag) => (
        <Link key={tag} to={{ search: address.getAll("tag").includes(tag) ? address.toString() : withFacet(address, "tag", tag) }} title={`Only with the tag ${tag}`}>{tag}</Link>
      ))}
      {tags.length > most && <span title={tags.slice(most).join(", ")}>+{tags.length - most}</span>}
    </span>
  );
}
