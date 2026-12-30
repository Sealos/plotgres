import { type ReactNode, useState } from "react";

import type { Named } from "../api/types";
import { iconOf, isQuestion, type LibraryKind } from "../app/library";
import { useSearched } from "../app/pages";
import { Picker, type PickerTriggerProps } from "./Picker";

/** A button that opens a search for a question or a dashboard, for a page that starts something about one. */
export function ChooseItem({
  kind,
  trigger,
  onChoose,
}: {
  kind: LibraryKind;
  trigger: (props: PickerTriggerProps) => ReactNode;
  onChoose: (item: Named) => void;
}) {
  const [search, setSearch] = useState("");
  const { items = [], loading, onMore, error } = useSearched(kind, search);
  return (
    <Picker
      label={kind === "questions" ? "Search questions" : "Search dashboards"}
      empty={
        error?.message ??
        (loading ? "Loading the list" : search !== "" ? "Nothing matches." : `There are no ${kind} yet.`)
      }
      groups={[
        {
          label: kind === "questions" ? "Questions" : "Dashboards",
          options: items.map((item) => ({
            key: item.id,
            label: item.name,
            icon: iconOf(item),
            ...(isQuestion(item) && { detail: item.connection.name }),
          })),
        },
      ]}
      onSearch={setSearch}
      hasMore={onMore !== undefined}
      trigger={trigger}
      onChoose={(key) => {
        const chosen = items.find(({ id }) => id === key);
        if (chosen !== undefined) {
          onChoose({ id: chosen.id, name: chosen.name });
        }
      }}
    />
  );
}
