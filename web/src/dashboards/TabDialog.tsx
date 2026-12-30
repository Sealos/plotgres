import { useState } from "react";

import { Button, Dialog, Form, type FormErrors, requireFields, TextField, textOf } from "../ui";
import type { EditedTab } from "./tabs";

/** What to do with the tabs. */
export type TabTask = { does: "add" } | { does: "rename" | "remove"; tab: EditedTab };

interface TabDialogProps {
  task: TabTask | undefined;
  tabs: readonly EditedTab[];
  /** How many cards are on the tab that is removed, or on a dashboard that has no tabs yet. */
  cards: number;
  onClose: () => void;
  /** With the name of the tab for the cards that are there, if it is the first one. */
  onAdd: (name: string, first: string | undefined) => void;
  onRename: (tab: EditedTab, name: string) => void;
  /** With the tab that gets its cards, or undefined to remove them too. */
  onRemove: (tab: EditedTab, to: EditedTab | undefined) => void;
}

const titles = { add: "Add a tab", rename: "Rename the tab", remove: "Remove the tab" } as const;

export function TabDialog({ task, onClose, ...props }: TabDialogProps) {
  return (
    <Dialog open={task !== undefined} title={titles[task?.does ?? "add"]} onClose={onClose}>
      {task?.does === "remove" ? (
        <RemoveForm {...props} tab={task.tab} onClose={onClose} />
      ) : (
        task !== undefined && (
          <NameForm {...props} tab={task.does === "rename" ? task.tab : undefined} onClose={onClose} />
        )
      )}
    </Dialog>
  );
}

function NameForm({
  tab,
  tabs,
  cards,
  onClose,
  onAdd,
  onRename,
}: Omit<TabDialogProps, "task" | "onRemove"> & { tab: EditedTab | undefined }) {
  const [errors, setErrors] = useState<FormErrors>();
  const asksForFirst = tab === undefined && tabs.length === 0 && cards > 0;
  return (
    <Form
      errors={errors}
      validate={(values) =>
        requireFields(values, {
          ...(asksForFirst ? { first: "Give this tab a name." } : {}),
          name: "Give the tab a name.",
        })
      }
      onSubmit={(values) => {
        const name = textOf(values, "name").trim();
        const first = asksForFirst ? textOf(values, "first").trim() : undefined;
        if (name === first || tabs.some((other) => other.key !== tab?.key && other.name === name)) {
          setErrors({ fields: { name: "Another tab has this name." } });
        } else if (tab === undefined) {
          onAdd(name, first);
        } else {
          onRename(tab, name);
        }
      }}
    >
      {asksForFirst && (
        <TextField
          name="first"
          label="Name of the tab with the cards that are here now"
          autoComplete="off"
          maxLength={100}
          defaultValue="Overview"
        />
      )}
      <TextField
        name="name"
        label={asksForFirst ? "Name of the new tab" : "Name"}
        autoComplete="off"
        maxLength={100}
        defaultValue={tab?.name}
        data-autofocus
      />
      <div>
        <Button type="submit" variant="primary">
          {tab === undefined ? "Add tab" : "Rename"}
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}

function RemoveForm({
  tab,
  tabs,
  cards,
  onClose,
  onRemove,
}: Pick<TabDialogProps, "tabs" | "cards" | "onClose" | "onRemove"> & { tab: EditedTab }) {
  const at = tabs.findIndex(({ key }) => key === tab.key);
  const next = tabs[at - 1] ?? tabs[at + 1];
  const count = cards === 1 ? "1 card" : `${String(cards)} cards`;
  return (
    <>
      <p>
        {tab.name} has {count}. The questions stay in the library in any case.
      </p>
      <div>
        {next !== undefined && (
          <Button
            variant="primary"
            data-autofocus
            onClick={() => {
              onRemove(tab, next);
            }}
          >
            Move {cards === 1 ? "it" : "them"} to {next.name}
          </Button>
        )}{" "}
        <Button
          onClick={() => {
            onRemove(tab, undefined);
          }}
        >
          Remove {cards === 1 ? "it" : "them"} too
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </>
  );
}
