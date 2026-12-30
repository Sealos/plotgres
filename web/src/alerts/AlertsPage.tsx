import { useState } from "react";

import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { ChooseItem } from "../builder/ChooseItem";
import { ResourceView } from "../app/ResourceView";
import { matches } from "../app/search";
import { SearchField } from "../app/SearchField";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { AlertList } from "./AlertList";
import { AlertsDialog } from "./AlertsDialog";
import type { Alert } from "./types";
import { describeCondition } from "./words";

/** The alerts of the person. Administrators see those of everybody. */
export function AlertsPage() {
  usePageTitle("Alerts");
  const { user } = useSession();
  const alerts = useResource<{ alerts: readonly Alert[] }>(
    user.role === "administrator" ? "/api/alerts/all" : "/api/alerts",
  );
  const [search, setSearch] = useState("");
  const [editing, setEditing] = useState<Alert>();
  /** The question that gets a new one. */
  const [chosen, setChosen] = useState<Named>();
  const create = (
    <ChooseItem
      kind="questions"
      onChoose={setChosen}
      trigger={(props) => (
        <Button {...props} variant="primary" icon="plus">
          New alert
        </Button>
      )}
    />
  );
  return (
    <>
      <PageHeader title="Alerts" actions={(alerts.data?.alerts.length ?? 0) > 0 && create}>
        {alerts.data !== undefined && alerts.data.alerts.length > 0 && (
          <SearchField label="Search alerts" value={search} onChange={setSearch} />
        )}
      </PageHeader>
      <ResourceView resource={alerts} loading="Loading the alerts" failed="The alerts could not be loaded">
        {({ alerts: items }) => {
          if (items.length === 0) {
            return (
              <EmptyState title="No alerts yet" action={create}>
                An alert tells people when the result of a question needs attention. Choose the question first. The bell
                on its page does the same.
              </EmptyState>
            );
          }
          const found = items.filter(({ name, question, owner, condition, titles }) =>
            matches(search, name, question?.name ?? "", owner.name, describeCondition(condition, titles)),
          );
          return found.length === 0 ? (
            <EmptyState title="Nothing found">
              No alert has these words in its name, its question or its condition.
            </EmptyState>
          ) : (
            <AlertList isWhole alerts={found} onEdit={setEditing} onChanged={alerts.reload} />
          );
        }}
      </ResourceView>
      <AlertsDialog
        open={editing !== undefined}
        questionId={editing?.question?.id ?? ""}
        alert={editing}
        onClose={() => {
          setEditing(undefined);
        }}
        onSaved={alerts.reload}
      />
      <AlertsDialog
        open={chosen !== undefined}
        isNew
        questionId={chosen?.id ?? ""}
        questionName={chosen?.name}
        onClose={() => {
          setChosen(undefined);
        }}
        onSaved={alerts.reload}
      />
    </>
  );
}
