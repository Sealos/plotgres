import { useState } from "react";

import { useResource } from "../api/useResource";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { matches } from "../app/search";
import { SearchField } from "../app/SearchField";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { EmptyState } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { AlertList } from "./AlertList";
import { AlertsDialog } from "./AlertsDialog";
import type { Alert } from "./types";
import { describeCondition } from "./words";

/** The alerts of the person. Administrators see those of everybody. */
export function AlertsPage() {
  usePageTitle("Alerts");
  const { user } = useSession();
  const alerts = useResource<{ alerts: readonly Alert[] }>(user.role === "administrator" ? "/api/alerts/all" : "/api/alerts");
  const [search, setSearch] = useState("");
  const [editing, setEditing] = useState<Alert>();
  return (
    <>
      <PageHeader title="Alerts">
        {alerts.data !== undefined && alerts.data.alerts.length > 0 && <SearchField label="Search alerts" value={search} onChange={setSearch} />}
      </PageHeader>
      <ResourceView resource={alerts} loading="Loading the alerts" failed="The alerts could not be loaded">
        {({ alerts: items }) => {
          if (items.length === 0) {
            return (
              <EmptyState title="No alerts yet" action={<LinkButton to="/questions">Choose a question</LinkButton>}>
                An alert tells people when the answer of a question needs attention. Open a question and choose Alerts.
              </EmptyState>
            );
          }
          const found = items.filter(({ name, question, owner, condition, titles }) => matches(search, name, question?.name ?? "", owner.name, describeCondition(condition, titles)));
          return found.length === 0
            ? <EmptyState title="Nothing found">No alert has these words in its name, its question or its condition.</EmptyState>
            : <AlertList isWhole alerts={found} onEdit={setEditing} onChanged={alerts.reload} />;
        }}
      </ResourceView>
      <AlertsDialog
        open={editing !== undefined}
        questionId={editing?.question?.id ?? ""}
        alert={editing}
        onClose={() => { setEditing(undefined); }}
        onSaved={alerts.reload}
      />
    </>
  );
}
