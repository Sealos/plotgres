import type { Filed } from "../api/types";
import { TimeAgo } from "./TimeAgo";

/** When something changed last, who did it, and whether a program did it for them. */
export function LastChange({
  item,
}: {
  item: Pick<Filed, "updated_by" | "updated_with_token"> & { updated_at: string };
}) {
  return (
    <>
      <TimeAgo time={item.updated_at} />
      {item.updated_by != null && ` by ${item.updated_by.name}`}
      {item.updated_with_token === true && " with a token"}
    </>
  );
}
