import { useEffect, useState } from "react";

import { describeError, toFormErrors } from "../api/failures";
import type { Dashboard } from "../api/types";
import { useLatest } from "../app/late";
import { toFields } from "../dashboards/filters";
import { noFilter } from "../dashboards/reach";
import { ValueField } from "../editor/Parameters";
import { listsOfDashboard } from "../lists/load";
import { RecipientFields } from "../recipients/RecipientFields";
import { type Channels, useRecipients } from "../recipients/recipients";
import styles from "../schedules/owned.module.css";
import { TimingFields, TimingWords } from "../schedules/TimingFields";
import { timingRefusals, useTiming } from "../schedules/timing";
import { useSession } from "../session/session";
import { sourceFor } from "../sql/choices";
import { labelOf, type ParameterInput, resolveParameters } from "../sql/parameters";
import { fromSentValue, type SentValue, toSentValue } from "../sql/several";
import { Button, Checkbox, Form, type FormErrors, FormFields, FormProblems, TextField, useToast } from "../ui";
import { ReportTrial } from "./ReportTrial";
import type { DashboardReports, ReportInput, ReportOnDashboard } from "./types";

interface ReportFormProps {
  dashboard: Dashboard;
  /** Without one, a new report is made. */
  report: ReportOnDashboard | undefined;
  settings: DashboardReports;
  channels: Channels;
  /** The values of the filters on the screen, for a new one. */
  values: ParameterInput;
  /** Called with whether something was entered that is not saved. */
  onChanged: (changed: boolean) => void;
  onCancel: () => void;
  onSaved: () => void;
}

const fieldOf = (filter: string) => `filter ${filter}`;

/** What to send, when, and to whom. */
export function ReportForm({
  dashboard,
  report,
  settings,
  channels,
  values: onScreen,
  onChanged,
  onCancel,
  onSaved,
}: ReportFormProps) {
  const { api, user } = useSession();
  const toast = useToast();
  const requests = useLatest();
  const [name, setName] = useState(report?.name ?? dashboard.name);
  const [values, setValues] = useState<ParameterInput>(() =>
    report === undefined
      ? onScreen
      : Object.fromEntries(
          Object.entries(report.filters).map(([filter, value]) => [
            filter,
            fromSentValue(value, dashboard.filters.find((other) => other.name === filter)?.multiple),
          ]),
        ),
  );
  const [includeFiles, setIncludeFiles] = useState(report?.include_files ?? false);
  const recipients = useRecipients(report?.destinations, channels);
  const timing = useTiming(report?.schedule ?? null, "weekly");
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const filters = toFields(dashboard.filters, dashboard.cards);
  const loadList = listsOfDashboard(api, dashboard.id, dashboard.filters);

  const entered = JSON.stringify([name, values, includeFiles, recipients.addresses, recipients.chosen, timing.times]);
  const [initial] = useState(entered);
  const changed = entered !== initial;
  useEffect(() => {
    onChanged(changed);
    return () => {
      onChanged(false);
    };
  }, [changed, onChanged]);

  const valueOf = (filter: string) => (Object.hasOwn(values, filter) ? (values[filter] ?? "") : "");
  const body: ReportInput = {
    name,
    schedule: timing.times,
    filters: Object.fromEntries(
      filters
        .map((filter): [string, SentValue] => [filter.name, toSentValue(valueOf(filter.name), filter.multiple)])
        .filter(([, value]) => value !== null),
    ),
    include_files: includeFiles,
    destinations: recipients.destinations,
  };
  /** What keeps the report from being made at all, by the names of the fields. */
  const problems = (): Record<string, string> => {
    const resolved = resolveParameters(filters, values);
    return {
      ...(name.trim() === "" ? { name: "Enter a name." } : {}),
      ...(resolved.ok
        ? {}
        : Object.fromEntries(Object.entries(resolved.problems).map(([filter, problem]) => [fieldOf(filter), problem]))),
    };
  };

  async function save() {
    const signal = requests.begin();
    setPending(true);
    try {
      await (report === undefined
        ? api.request(`/api/dashboards/${dashboard.id}/reports`, { method: "POST", body })
        : api.request(`/api/reports/${report.id}`, { method: "PUT", body }));
      toast("success", `The report ${name.trim()} was saved.`);
      if (!signal.aborted) {
        onSaved();
      }
    } catch (error) {
      if (signal.aborted) {
        toast("error", `The report was not saved. ${describeError(error)}`);
      } else {
        setErrors(
          toFormErrors(error, {
            ...timingRefusals,
            ...recipients.refusals,
            invalid_name: "name",
            recipients_required: "recipients",
          }),
        );
      }
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      placesProblems
      validate={() => ({ ...problems(), ...timing.problems() })}
      onSubmit={() => {
        void save();
      }}
    >
      <p>
        The dashboard runs with your access each time. <strong>Recipients may have no access to Plotgres</strong>, and
        see everything that is in the report.
      </p>
      {(report?.lost_filters ?? 0) > 0 && (
        <p>
          <strong>Nothing is sent until you save this report again.</strong> It has a value for a filter that is not on
          the dashboard any more, or acts on no card that you can see. Then it goes on without that filter.
        </p>
      )}
      <FormFields saving={pending}>
        <TextField
          name="name"
          label="Name"
          data-autofocus
          maxLength={200}
          value={name}
          onChange={(event) => {
            setName(event.target.value);
          }}
          hint="The subject of the email."
        />
        {filters.length > 0 && (
          <fieldset className={styles.choices}>
            <legend>Filters</legend>
            {filters.map((filter) => (
              <ValueField
                empty={noFilter}
                mayBeEmpty={!filter.required || filter.defaultValue !== null}
                key={`${filter.name} ${filter.type}`}
                name={fieldOf(filter.name)}
                label={labelOf(filter)}
                type={filter.type}
                multiple={filter.multiple}
                source={sourceFor(filter, filters, values, loadList)}
                value={valueOf(filter.name)}
                fallback={filter.defaultValue}
                optional={!filter.required && filter.defaultValue === null}
                onChange={(value) => {
                  setValues({ ...values, [filter.name]: value });
                }}
              />
            ))}
          </fieldset>
        )}
        <TimingFields timing={timing} label="Send it" leastMinutes={60} />
      </FormFields>
      <TimingWords timing={timing} />
      <FormFields saving={pending}>
        <RecipientFields
          recipients={recipients}
          hasEmail={settings.channels.includes("email")}
          hint="One per line, at most 10."
          nowhere={`${user.role === "administrator" ? "Set up" : "An administrator has to set up"} email, Slack, Teams or a webhook before a report can be sent.`}
        />
        <Checkbox
          name="includeFiles"
          label="Add a CSV file for each result"
          checked={includeFiles}
          onChange={(event) => {
            setIncludeFiles(event.target.checked);
          }}
          hint="Only to emails. A file has at most 2 MB, and all together 4 MB."
        />
      </FormFields>
      {/* An answer about something else would mislead. Recipients and times do not change it. */}
      <ReportTrial
        key={JSON.stringify([body.name, body.filters, body.include_files, body.schedule.time_zone])}
        dashboardId={dashboard.id}
        report={body}
        isReady={Object.keys(problems()).length === 0}
        mayTest={settings.may_test}
      />
      <FormProblems />
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          Save report
        </Button>{" "}
        <Button variant="quiet" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}
