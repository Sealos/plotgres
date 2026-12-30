import { useState } from "react";

import type { Dashboard } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { useUnsavedChanges } from "../app/useUnsavedChanges";
import { useChannels } from "../recipients/recipients";
import type { ParameterInput } from "../sql/parameters";
import { Button, Dialog, LoadingState } from "../ui";
import { ReportForm } from "./ReportForm";
import { ReportList } from "./ReportList";
import type { DashboardReports } from "./types";

interface ReportsDialogProps {
  dashboardId: string;
  /** Opens the form for a new report, and closes with it. */
  isNew?: boolean;
  /** Opens the form of this report, and closes with it. Without one, the dialog lists those of the dashboard. */
  reportId?: string;
  /** The values of the filters on the screen, for a new one. */
  values?: ParameterInput;
  onClose: () => void;
  onSaved?: () => void;
}

const none: ParameterInput = {};

/** The reports of a dashboard, and the form for one. Render it only while it is open. */
export function ReportsDialog({ onClose, ...props }: ReportsDialogProps) {
  const [changed, setChanged] = useState(false);
  const { ask, dialog } = useUnsavedChanges(changed);
  return (
    <Dialog
      open
      wide
      title={props.isNew === true ? "New report" : props.reportId === undefined ? "Reports" : "Edit report"}
      loses={false}
      onClose={() => {
        ask(onClose);
      }}
    >
      <Content {...props} onClose={onClose} onChanged={setChanged} ask={ask} />
      {dialog}
    </Dialog>
  );
}

interface ContentProps extends ReportsDialogProps {
  onChanged: (changed: boolean) => void;
  /** Does something that gives up what was entered, once the person agrees. */
  ask: (action: () => void) => void;
}

function Content({
  dashboardId,
  isNew = false,
  reportId,
  values = none,
  onClose,
  onSaved,
  onChanged,
  ask,
}: ContentProps) {
  const reports = useResource<DashboardReports>(`/api/dashboards/${dashboardId}/reports`);
  const dashboard = useResource<Dashboard>(`/api/dashboards/${dashboardId}`);
  const { channels, loading } = useChannels();
  /** The identifier of the one in the form. */
  const [editing, setEditing] = useState<string | undefined>(isNew ? "new" : reportId);
  const leave = () => {
    if (reportId === undefined && !isNew) {
      setEditing(undefined);
    } else {
      onClose();
    }
  };
  return (
    <ResourceView resource={reports} loading="Loading the reports" failed="The reports could not be loaded">
      {(data) =>
        editing === "new" && data.refusal !== null ? (
          <p>{data.refusal}</p>
        ) : editing !== undefined && editing !== "new" && !data.reports.some(({ id }) => id === editing) ? (
          <p>This report was deleted, or belongs to someone else now.</p>
        ) : editing !== undefined ? (
          <ResourceView resource={dashboard} loading="Loading the dashboard" failed="The dashboard could not be loaded">
            {(shown) =>
              loading ? (
                <LoadingState>Loading the channels</LoadingState>
              ) : (
                <ReportForm
                  dashboard={shown}
                  report={data.reports.find(({ id }) => id === editing)}
                  settings={data}
                  channels={channels}
                  values={values}
                  onChanged={onChanged}
                  onCancel={() => {
                    ask(leave);
                  }}
                  onSaved={() => {
                    reports.reload();
                    onSaved?.();
                    leave();
                  }}
                />
              )
            }
          </ResourceView>
        ) : (
          <>
            {data.reports.length === 0 ? (
              <p>A report sends this dashboard to people regularly, by email, to Slack or Teams, or to a webhook.</p>
            ) : (
              <ReportList
                reports={data.reports}
                onEdit={({ id }) => {
                  setEditing(id);
                }}
                onChanged={reports.reload}
              />
            )}
            {data.refusal === null ? (
              <div>
                <Button
                  icon="plus"
                  onClick={() => {
                    setEditing("new");
                  }}
                >
                  New report
                </Button>
              </div>
            ) : (
              <p>{data.refusal}</p>
            )}
          </>
        )
      }
    </ResourceView>
  );
}
