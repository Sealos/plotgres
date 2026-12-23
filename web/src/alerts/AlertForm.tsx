import { useEffect, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError, toFormErrors } from "../api/failures";
import { useLatest } from "../app/late";
import { TimingFields, TimingWords } from "../schedules/TimingFields";
import { timingRefusals, useTiming } from "../schedules/timing";
import { describeRecipient } from "../settings/deliveries";
import { useSession } from "../session/session";
import { Button, Checkbox, Form, type FormErrors, FormFields, FormProblems, Select, TextArea, TextField, useToast } from "../ui";
import styles from "./alerts.module.css";
import type { Alert, AlertInput, Condition, ConditionKind, Finding, QuestionAlerts, Repetition, SlackChannels } from "./types";
import { addressesIn, comparesNumber, conditionNames, describeFinding, pauseOptions, repeatNames } from "./words";

const optionsOf = (names: Record<string, string>) => Object.entries(names).map(([value, label]) => ({ value, label }));
const decimal = /^-?\d+(\.\d+)?$/;

interface AlertFormProps {
  questionId: string;
  /** Without one, a new alert is made. */
  alert: Alert | undefined;
  settings: QuestionAlerts;
  slack: SlackChannels;
  /** The names of the columns of the last result, if there is one. */
  columns: readonly string[];
  /** Whether the page has changes of the question that are not saved. */
  isQuestionChanged: boolean;
  /** Called with whether something was entered that is not saved. */
  onChanged: (changed: boolean) => void;
  onCancel: () => void;
  onSaved: () => void;
}

/** What to look for, when, and whom to tell. */
export function AlertForm({ questionId, alert, settings, slack, columns, isQuestionChanged, onChanged, onCancel, onSaved }: AlertFormProps) {
  const { api } = useSession();
  const toast = useToast();
  const requests = useLatest();
  const [name, setName] = useState(alert?.name ?? "");
  const [kind, setKind] = useState<ConditionKind>(alert?.condition.kind ?? "above");
  const [column, setColumn] = useState(alert?.condition.column ?? "");
  const [lower, setLower] = useState(alert?.condition.lower ?? "");
  const [upper, setUpper] = useState(alert?.condition.upper ?? "");
  const [repeat, setRepeat] = useState<Repetition["kind"]>(alert?.repeat.kind ?? "once");
  const [pause, setPause] = useState(alert?.repeat.pause_minutes ?? 1440);
  const [include, setInclude] = useState(alert?.include ?? { question: false, condition: false, value: false });
  const [addresses, setAddresses] = useState(() => alert?.destinations.filter(({ channel }) => channel === "email").map(({ recipient }) => recipient).join("\n") ?? "");
  const [chosen, setChosen] = useState<readonly string[]>(() => alert === undefined
    ? slack.default === null ? [] : [slack.default] // An administrator chose it to be suggested.
    : alert.destinations.filter(({ channel }) => channel === "slack").map(({ recipient }) => recipient));
  // One that may not be used any more can still be taken away.
  const [channels] = useState(() => [...new Set([...slack.channels, ...chosen])]);
  const timing = useTiming(alert?.schedule ?? null, "hourly");
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  /** Those of the last try. */
  const [found, setFound] = useState<readonly string[]>([]);

  const entered = JSON.stringify([name, kind, column, lower, upper, repeat, pause, include, addresses, chosen, timing.times]);
  const [initial] = useState(entered);
  const changed = entered !== initial;
  useEffect(() => {
    onChanged(changed);
    return () => { onChanged(false); };
  }, [changed, onChanged]);

  const hasLower = kind === "below" || kind === "outside";
  const hasUpper = kind === "above" || kind === "outside";
  const condition: Condition = {
    kind,
    ...(comparesNumber(kind) ? { column } : {}),
    ...(hasLower ? { lower: lower.trim() } : {}),
    ...(hasUpper ? { upper: upper.trim() } : {}),
  };
  const conditionProblems = (): Record<string, string> => {
    const enter = "Enter a number, for example 1000 or 0.5.";
    return {
      ...(comparesNumber(kind) && column === "" ? { column: "Enter the name of a column of the result." } : {}),
      ...(hasLower && !decimal.test(lower.trim()) ? { lower: enter } : {}),
      ...(hasUpper && !decimal.test(upper.trim()) ? { upper: enter } : {}),
    };
  };
  const refusals = { ...timingRefusals, invalid_name: "name", invalid_column: "column", invalid_bound: hasUpper ? "upper" : "lower", invalid_recipient: "recipients",
    recipient_not_allowed: "recipients", too_many_destinations: "recipients",
    // The first one that is not on the list any more. If the list is older, the message stands above the buttons.
    channel_not_allowed: `slack ${chosen.find((channel) => !slack.channels.includes(channel)) ?? ""}` };

  async function save() {
    const signal = requests.begin();
    setPending(true);
    const body: AlertInput = {
      name,
      condition,
      schedule: timing.times,
      repeat: repeat === "after_pause" ? { kind: repeat, pause_minutes: pause } : { kind: repeat },
      include: { ...include, value: include.value && settings.may_include_value },
      destinations: [
        ...addressesIn(addresses).map((recipient) => ({ channel: "email", recipient })),
        ...chosen.map((recipient) => ({ channel: "slack", recipient })),
      ],
    };
    try {
      await (alert === undefined
        ? api.request(`/api/questions/${questionId}/alerts`, { method: "POST", body })
        : api.request(`/api/alerts/${alert.id}`, { method: "PUT", body }));
      toast("success", `The alert ${name.trim()} was saved.`);
      if (!signal.aborted) {
        onSaved();
      }
    } catch (error) {
      if (signal.aborted) {
        toast("error", `The alert was not saved. ${describeError(error)}`);
      } else {
        setErrors(toFormErrors(error, refusals));
      }
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      placesProblems
      validate={() => ({ ...(name.trim() === "" ? { name: "Enter a name." } : {}), ...conditionProblems(), ...timing.problems() })}
      onSubmit={() => { void save(); }}
    >
      <p>
        The question runs with your access and the default values of its parameters.
        {isQuestionChanged && " It runs as it was saved: your changes on this page do not count until you save the question."}
      </p>
      <FormFields saving={pending}>
        <TextField name="name" label="Name" data-autofocus maxLength={200} value={name} onChange={(event) => { setName(event.target.value); }}
          hint="Every message has it, so write nothing secret." />
        <Select name="condition" label="Tell people when" options={optionsOf(conditionNames)} value={kind}
          onChange={(event) => { setKind(event.target.value as ConditionKind); }}
          {...(kind === "failure" ? { hint: "PostgreSQL returns an error for the query, the query takes too long, or the database cannot be reached. For any other reason, the check has no answer." } : {})} />
        {comparesNumber(kind) && (
          <TextField name="column" label="Column" value={column} onChange={(event) => { setColumn(event.target.value); }}
            suggestions={[...new Set(found.length > 0 ? found : columns)]}
            hint="As it is written above the result. Its value in the first row is compared. If that is no number, the alert says so." />
        )}
        {hasLower && <TextField name="lower" label="Lower limit" inputMode="decimal" value={lower} onChange={(event) => { setLower(event.target.value); }} />}
        {hasUpper && <TextField name="upper" label="Upper limit" inputMode="decimal" value={upper} onChange={(event) => { setUpper(event.target.value); }} />}
        {/* Another condition starts without the answer of this one. */}
        <TryCondition key={JSON.stringify(condition)} questionId={questionId} condition={condition} isWhole={Object.keys(conditionProblems()).length === 0} onColumns={setFound} />
        <TimingFields timing={timing} label="Check it" />
      </FormFields>
      <TimingWords timing={timing} />
      <FormFields saving={pending}>
        <Select name="repeat" label="While the condition is met, send a message" options={optionsOf(repeatNames)} value={repeat}
          onChange={(event) => { setRepeat(event.target.value as Repetition["kind"]); }} hint="There is also one when it is normal again, and when Plotgres cannot tell." />
        {repeat === "after_pause" && (
          <Select name="pause" label="Pause" options={pauseOptions(pause)} value={String(pause)} onChange={(event) => { setPause(Number(event.target.value)); }} />
        )}
        {settings.channels.includes("email") || addresses !== "" ? (
          <TextArea name="recipients" label="Email addresses" optional rows={3} value={addresses} onChange={(event) => { setAddresses(event.target.value); }}
            hint="One on each line. Without any recipient, the alert only shows its state in the list." />
        ) : <p>This Plotgres cannot send email. {channels.length === 0 && "The alert only shows its state in the list, until an administrator sets up email or Slack."}</p>}
        {channels.length > 0 && (
          <fieldset className={styles.choices}>
            <legend>Channels of Slack</legend>
            {channels.map((channel) => (
              <Checkbox key={channel} name={`slack ${channel}`} label={channel === "webhook" ? describeRecipient({ channel: "slack", recipient: channel }) : channel} checked={chosen.includes(channel)}
                onChange={(event) => { setChosen(event.target.checked ? [...chosen, channel] : chosen.filter((other) => other !== channel)); }} />
            ))}
          </fieldset>
        )}
        <fieldset className={styles.choices}>
          <legend>What messages say besides the name</legend>
          <p>Recipients may have no access to Plotgres. Choose only what they may know.</p>
          <Checkbox name="includeQuestion" label="The name of the question" checked={include.question}
            onChange={(event) => { setInclude({ ...include, question: event.target.checked }); }} />
          <Checkbox name="includeCondition" label="The condition, with its column and limits" checked={include.condition}
            onChange={(event) => { setInclude({ ...include, condition: event.target.checked }); }} />
          <Checkbox name="includeValue" label="The value, or the number of rows" checked={include.value && settings.may_include_value} disabled={!settings.may_include_value}
            onChange={(event) => { setInclude({ ...include, value: event.target.checked }); }}
            {...(settings.may_include_value ? {} : { hint: "An administrator does not allow stored results for this connection." })} />
        </fieldset>
      </FormFields>
      <FormProblems />
      <div>
        <Button type="submit" variant="primary" pending={pending}>Save alert</Button>{" "}
        <Button variant="quiet" onClick={onCancel}>Cancel</Button>
      </div>
    </Form>
  );
}

/** Runs the question once and says what the alert would find. */
function TryCondition({ questionId, condition, isWhole, onColumns }: {
  questionId: string;
  condition: Condition;
  isWhole: boolean;
  onColumns: (names: readonly string[]) => void;
}) {
  const { api } = useSession();
  const tries = useLatest();
  const [pending, setPending] = useState(false);
  const [answer, setAnswer] = useState("");

  async function run() {
    const signal = tries.begin();
    setPending(true);
    setAnswer("");
    try {
      const finding = await api.request<Finding>(`/api/questions/${questionId}/alerts/test`, { method: "POST", body: { condition }, signal });
      setAnswer(describeFinding(condition, finding));
      onColumns(finding.columns);
    } catch (error) {
      if (isAborted(error, signal)) {
        return;
      }
      setAnswer(`It could not be tried. ${describeError(error)}`);
    }
    setPending(false);
  }

  return (
    <div className={styles.try}>
      <Button pending={pending} disabled={!isWhole} onClick={() => { void run(); }}>Try it</Button>
      <span role="status">{answer}</span>
    </div>
  );
}
