import { useEffect, useEffectEvent, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError, toFormErrors } from "../api/failures";
import { useLatest } from "../app/late";
import { RecipientFields } from "../recipients/RecipientFields";
import { type Channels, useRecipients } from "../recipients/recipients";
import { isNumeric, isReference, isTemporal, type ResultColumn, type ResultSet } from "../results/resultSet";
import { type Axis, oldestBy as findOldest, seriesBy } from "../results/timeline";
import styles from "../schedules/owned.module.css";
import { TimingFields, TimingWords } from "../schedules/TimingFields";
import { timingRefusals, useTiming } from "../schedules/timing";
import { useSession } from "../session/session";
import {
  Button,
  Checkbox,
  Fold,
  Form,
  type FormErrors,
  FormFields,
  FormProblems,
  Select,
  TextField,
  useToast,
} from "../ui";
import type { Alert, AlertInput, Condition, ConditionKind, Finding, QuestionAlerts, Repetition } from "./types";
import {
  comparesNumber,
  conditionNames,
  describeCondition,
  describeFinding,
  pauseOptions,
  repeatNames,
  type Titles,
} from "./words";

const optionsOf = (names: Record<string, string>) => Object.entries(names).map(([value, label]) => ({ value, label }));
/** A value of the field for the row. No column has an empty name. */
const firstRow = "";
/** Names that two columns have cannot be chosen. */
const chosenBy = (isRight: (type: string) => boolean) => (fields: readonly ResultColumn[]) =>
  fields.filter(
    ({ name, type }) => name !== "" && isRight(type) && fields.filter((other) => other.name === name).length === 1,
  );
const numbersIn = chosenBy(isNumeric);
const datesIn = chosenBy(isTemporal);
/** The number that is meant if there is only one, besides those that name something. */
function onlyNumber(fields: readonly ResultColumn[]): string {
  const amounts = numbersIn(fields).filter(({ name }) => !isReference(name));
  return amounts.length === 1 ? (amounts[0]?.name ?? "") : "";
}
const longestName = 200;
const decimal = /^-?\d+(\.\d+)?$/;

interface AlertFormProps {
  questionId: string;
  questionName: string | undefined;
  /** Without one, a new alert is made. */
  alert: Alert | undefined;
  settings: QuestionAlerts;
  channels: Channels;
  /** The last result, if there is one. */
  result: ResultSet | undefined;
  /** What the question draws. */
  axis: Axis | undefined;
  /** Whether the page has changes of the question that are not saved. */
  isQuestionChanged: boolean;
  /** Called with whether something was entered that is not saved. */
  onChanged: (changed: boolean) => void;
  onCancel: () => void;
  onSaved: () => void;
}

/** What to look for, when, and whom to tell. */
export function AlertForm({
  questionId,
  questionName,
  alert,
  settings,
  channels,
  result,
  axis,
  isQuestionChanged,
  onChanged,
  onCancel,
  onSaved,
}: AlertFormProps) {
  const { api, user } = useSession();
  const toast = useToast();
  const requests = useLatest();
  const [name, setName] = useState(alert?.name ?? "");
  const nameField = useRef<HTMLInputElement>(null);
  const [kind, setKind] = useState<ConditionKind>(alert?.condition.kind ?? "above");
  /** Those of the last try, or of the result on the page. */
  const [fields, setFields] = useState<readonly ResultColumn[]>(result?.columns ?? []);
  /** Until somebody chooses, a new alert has the only number of the result. */
  const [chosenColumn, setColumn] = useState(alert?.condition.column);
  const [suggestedColumn, setSuggestedColumn] = useState(() => onlyNumber(fields));
  const column = chosenColumn ?? suggestedColumn;
  /** The column by which the result is a time series, if it is one. */
  const [series, setSeries] = useState(() => result && seriesBy(result, axis));
  /** Until somebody chooses, a new alert reads the latest row of a time series, and the first one of anything else. */
  const [row, setRow] = useState<string | undefined>(
    alert?.condition.column === undefined ? undefined : (alert.condition.latest_by ?? firstRow),
  );
  const latestBy = row ?? datesIn(fields).find(({ name: each }) => each === series)?.name ?? firstRow;
  const [oldestBy, setOldestBy] = useState(() => alert?.oldest_by ?? (result && findOldest(result, axis)) ?? null);
  /** Whether the first row is meant although it is the oldest. */
  const [isFirstMeant, setFirstMeant] = useState(alert?.first_row_meant ?? false);
  const [lower, setLower] = useState(alert?.condition.lower ?? "");
  const [upper, setUpper] = useState(alert?.condition.upper ?? "");
  const [repeat, setRepeat] = useState<Repetition["kind"]>(alert?.repeat.kind ?? "once");
  const [pause, setPause] = useState(alert?.repeat.pause_minutes ?? 1440);
  const [include, setInclude] = useState(alert?.include ?? { question: false, condition: false, value: false });
  const recipients = useRecipients(alert?.destinations, channels);
  const timing = useTiming(alert?.schedule ?? null, "hourly");
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  const entered = JSON.stringify([
    name,
    kind,
    chosenColumn,
    row,
    isFirstMeant,
    lower,
    upper,
    repeat,
    pause,
    include,
    recipients.addresses,
    recipients.chosen,
    timing.times,
  ]);
  const [initial] = useState(entered);
  const changed = entered !== initial;
  useEffect(() => {
    onChanged(changed);
    return () => {
      onChanged(false);
    };
  }, [changed, onChanged]);

  /** Copied, because an alert must not change when somebody else moves a line in a chart. */
  const goalsFor = (value: string, take: (value: string) => void) =>
    (axis?.limits ?? [])
      .filter((limit) => decimal.test(limit.value) && limit.value !== value.trim())
      .map((limit) => (
        <Button
          key={`${limit.label} ${limit.value}`}
          onClick={() => {
            take(limit.value);
          }}
        >{`Use ${limit.label} of the chart: ${limit.value}`}</Button>
      ));

  const titles: Titles = {
    ...alert?.titles,
    ...Object.fromEntries(fields.flatMap(({ name: field, title }) => (title === undefined ? [] : [[field, title]]))),
  };
  const hasLower = kind === "below" || kind === "outside";
  const hasUpper = kind === "above" || kind === "outside";
  const withoutRow: Condition = {
    kind,
    ...(comparesNumber(kind) ? { column } : {}),
    ...(hasLower ? { lower: lower.trim() } : {}),
    ...(hasUpper ? { upper: upper.trim() } : {}),
  };
  const condition: Condition = {
    ...withoutRow,
    ...(comparesNumber(kind) && latestBy !== firstRow ? { latest_by: latestBy } : {}),
  };
  const conditionProblems = (): Record<string, string> => {
    const enter = "Enter a number, for example 1000 or 0.5.";
    return {
      ...(comparesNumber(kind) && column === "" ? { column: "Choose a column of the result." } : {}),
      ...(hasLower && !decimal.test(lower.trim()) ? { lower: enter } : {}),
      ...(hasUpper && !decimal.test(upper.trim()) ? { upper: enter } : {}),
    };
  };
  const isWhole = Object.keys(conditionProblems()).length === 0;
  const suggestedName = [questionName ?? "", isWhole ? describeCondition(withoutRow, titles) : ""]
    .filter((part) => part !== "")
    .join(": ")
    .slice(0, longestName);
  const refusals = {
    ...timingRefusals,
    invalid_name: "name",
    invalid_column: "column",
    invalid_latest_by: "row",
    invalid_bound: hasUpper ? "upper" : "lower",
    ...recipients.refusals,
  };

  async function save() {
    const signal = requests.begin();
    setPending(true);
    const body: AlertInput = {
      name,
      condition,
      schedule: timing.times,
      repeat: repeat === "after_pause" ? { kind: repeat, pause_minutes: pause } : { kind: repeat },
      include: { ...include, value: include.value && settings.may_include_value },
      destinations: recipients.destinations,
      ...(isFirstMeant && comparesNumber(kind) && latestBy === firstRow ? { first_row_meant: true } : {}),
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
      validate={() => ({
        ...(name.trim() === "" ? { name: "Enter a name." } : {}),
        ...conditionProblems(),
        ...timing.problems(),
      })}
      onSubmit={() => {
        void save();
      }}
    >
      <p>
        The question runs with your access and the default values of its parameters.
        {isQuestionChanged &&
          " It runs as it was saved: your changes on this page do not count until you save the question."}
      </p>
      <FormFields saving={pending}>
        <TextField
          ref={nameField}
          name="name"
          label="Name"
          data-autofocus
          maxLength={longestName}
          value={name}
          onChange={(event) => {
            setName(event.target.value);
          }}
          hint="It appears in every message, so do not include anything confidential."
        />
        {/* Only on request, because the recipients then know what the question is called. */}
        {name === "" && suggestedName !== "" && (
          <div className={styles.try}>
            <Button
              aria-label={`Use this name: ${suggestedName}`}
              onClick={() => {
                setName(suggestedName);
                // The button goes away.
                nameField.current?.focus();
              }}
            >
              Use this name
            </Button>
            <span>{suggestedName}</span>
          </div>
        )}
        <Select
          name="condition"
          label="Alert when"
          options={optionsOf(conditionNames)}
          value={kind}
          onChange={(event) => {
            setKind(event.target.value as ConditionKind);
          }}
          {...(kind === "failure"
            ? {
                hint: "PostgreSQL returns an error for the query, the query takes too long, or the database cannot be reached. If anything else goes wrong, the check fails, and Plotgres cannot tell whether the condition is met.",
              }
            : {})}
        />
        {comparesNumber(kind) && (
          <ComparedNumber
            questionId={questionId}
            readsAtOnce={alert === undefined}
            fields={fields}
            titles={titles}
            column={column}
            onColumn={setColumn}
            latestBy={latestBy}
            onLatestBy={setRow}
            oldestBy={isFirstMeant ? null : oldestBy}
            onKeepFirst={() => {
              setRow(firstRow);
              setFirstMeant(true);
            }}
            mayGrow={hasLower}
            onFields={(next, by, oldest) => {
              setFields(next);
              setSeries(by);
              setOldestBy(oldest);
              if (column === "") {
                setSuggestedColumn(onlyNumber(next));
              }
            }}
          />
        )}
        {hasLower && (
          <TextField
            name="lower"
            label="Lower limit"
            inputMode="decimal"
            value={lower}
            onChange={(event) => {
              setLower(event.target.value);
            }}
          />
        )}
        {hasLower && goalsFor(lower, setLower)}
        {hasUpper && (
          <TextField
            name="upper"
            label="Upper limit"
            inputMode="decimal"
            value={upper}
            onChange={(event) => {
              setUpper(event.target.value);
            }}
          />
        )}
        {hasUpper && goalsFor(upper, setUpper)}
        {/* Another condition starts without the answer of this one. */}
        <TryCondition
          key={JSON.stringify(condition)}
          questionId={questionId}
          condition={condition}
          titles={titles}
          isWhole={isWhole}
          onFound={({ fields: next = [], oldest_by: oldest = null }) => {
            if (next.length > 0) {
              // Otherwise the question failed, which says nothing about its rows.
              setFields(next);
              setOldestBy(oldest);
            }
          }}
        />
        <TimingFields timing={timing} label="Check it" />
      </FormFields>
      <TimingWords timing={timing} />
      <FormFields saving={pending}>
        <Select
          name="repeat"
          label="While the condition is met, send a message"
          options={optionsOf(repeatNames)}
          value={repeat}
          onChange={(event) => {
            setRepeat(event.target.value as Repetition["kind"]);
          }}
          hint="There is also a message when it is back to normal, and when a check fails."
        />
        {repeat === "after_pause" && (
          <Select
            name="pause"
            label="Pause"
            options={pauseOptions(pause)}
            value={String(pause)}
            onChange={(event) => {
              setPause(Number(event.target.value));
            }}
          />
        )}
        <RecipientFields
          recipients={recipients}
          hasEmail={settings.channels.includes("email")}
          optional
          hint="One per line. Without recipients, the alert only shows its state in the list."
          nowhere={`The alert only shows its state in the list, until ${user.role === "administrator" ? "you set up" : "an administrator sets up"} email, Slack, Teams or a webhook.`}
        />
        <Fold title="What messages say besides the name" open={include.question || include.condition || include.value}>
          <p>Recipients may have no access to Plotgres. Choose only what they may know.</p>
          <Checkbox
            name="includeQuestion"
            label="The name of the question"
            checked={include.question}
            onChange={(event) => {
              setInclude({ ...include, question: event.target.checked });
            }}
          />
          <Checkbox
            name="includeCondition"
            label="The condition, with its column and limits"
            checked={include.condition}
            onChange={(event) => {
              setInclude({ ...include, condition: event.target.checked });
            }}
          />
          <Checkbox
            name="includeValue"
            label="The value, or the number of rows"
            checked={include.value && settings.may_include_value}
            disabled={!settings.may_include_value}
            onChange={(event) => {
              setInclude({ ...include, value: event.target.checked });
            }}
            {...(settings.may_include_value
              ? {}
              : { hint: "An administrator does not allow stored results for this connection." })}
          />
        </Fold>
      </FormFields>
      <FormProblems />
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          Save alert
        </Button>{" "}
        <Button variant="quiet" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}

interface ComparedNumberProps {
  questionId: string;
  /** Whether the columns are asked for without a click if they are not known. */
  readsAtOnce: boolean;
  fields: readonly ResultColumn[];
  titles: Titles;
  column: string;
  onColumn: (name: string) => void;
  latestBy: string;
  onLatestBy: (name: string) => void;
  oldestBy: string | null;
  onKeepFirst: () => void;
  /** Whether a number that is not whole yet can meet the condition. */
  mayGrow: boolean;
  onFields: (fields: readonly ResultColumn[], seriesBy: string | undefined, oldestBy: string | null) => void;
}

/** Which number is compared: its column and its row. */
function ComparedNumber({
  questionId,
  readsAtOnce,
  fields,
  titles,
  column,
  onColumn,
  latestBy,
  onLatestBy,
  oldestBy,
  onKeepFirst,
  mayGrow,
  onFields,
}: ComparedNumberProps) {
  const { api } = useSession();
  const [pending, setPending] = useState(false);
  const [problem, setProblem] = useState("");
  const title = (name: string) => titles[name] ?? name;
  // What the result lost stays visible, so that it can be replaced.
  const having = (name: string, all: readonly ResultColumn[]) => {
    const names = all.map(({ name: each }) => each);
    return [...(name === "" || names.includes(name) ? [] : [name]), ...names];
  };
  const dates = datesIn(fields);

  async function read() {
    setPending(true);
    setProblem("");
    try {
      const {
        fields: found = [],
        series_by: by,
        oldest_by: oldest = null,
        problem: why,
      } = await api.request<Finding>(`/api/questions/${questionId}/alerts/test`, {
        method: "POST",
        body: { condition: { kind: "rows" } },
      });
      if (found.length === 0) {
        setProblem(`The columns could not be read. ${why ?? "The question returned none."}`);
      } else {
        onFields(found, by ?? undefined, oldest);
      }
    } catch (error) {
      setProblem(`The columns could not be read. ${describeError(error)}`);
    }
    setPending(false);
  }
  const isRead = useRef(!readsAtOnce || fields.length > 0);
  const readOnce = useEffectEvent(() => {
    void read();
  });
  useEffect(() => {
    if (!isRead.current) {
      isRead.current = true;
      readOnce();
    }
  }, []);

  return (
    <>
      <Select
        name="column"
        label="Column"
        value={column}
        onChange={(event) => {
          onColumn(event.target.value);
        }}
        options={[
          ...(column === "" ? [{ value: "", label: "Choose a column" }] : []),
          ...having(column, numbersIn(fields)).map((name) => ({ value: name, label: title(name) })),
        ]}
        {...(fields.length > 0 && numbersIn(fields).length === 0
          ? { hint: "The result has no column with numbers. Convert one in the query, for example with ::numeric." }
          : {})}
      />
      {fields.length === 0 && (
        <div className={styles.try}>
          <Button
            pending={pending}
            onClick={() => {
              void read();
            }}
          >
            Read the columns
          </Button>
          <span role="status">{problem === "" ? "Runs the question once, to offer its columns." : problem}</span>
        </div>
      )}
      <Select
        name="row"
        label="Row"
        value={latestBy}
        onChange={(event) => {
          onLatestBy(event.target.value);
        }}
        options={[
          ...having(latestBy, dates).map((name) => ({ value: name, label: `The latest by ${title(name)}` })),
          { value: firstRow, label: "The first row" },
        ]}
        hint={
          latestBy === firstRow
            ? "In the order of the question."
            : `Uses the most recent row up to now, including a period that is still running. Later dates, such as those of a forecast, do not count.${mayGrow ? " The number of a period that is still running can grow, and be below a limit until it is over." : ""} ${dates.some(({ name, type }) => name === latestBy && type === "timestamp without time zone") ? " These times have no time zone, so they count as times in that of the connection." : ""} If Plotgres cannot tell which row is the latest, the check fails.`
        }
      />
      {latestBy === firstRow && oldestBy !== null && (
        <div className={styles.try}>
          <span
            className={styles.warning}
            role="status"
          >{`The first row is the oldest one by ${title(oldestBy)}.`}</span>
          <Button
            onClick={() => {
              onLatestBy(oldestBy);
            }}
          >
            Use the latest row
          </Button>
          <Button variant="quiet" onClick={onKeepFirst}>
            Keep the first row
          </Button>
        </div>
      )}
    </>
  );
}

/** Runs the question once and says what the alert would find. */
function TryCondition({
  questionId,
  condition,
  titles,
  isWhole,
  onFound,
}: {
  questionId: string;
  condition: Condition;
  titles: Titles;
  isWhole: boolean;
  onFound: (finding: Finding) => void;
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
      const finding = await api.request<Finding>(`/api/questions/${questionId}/alerts/test`, {
        method: "POST",
        body: { condition },
        signal,
      });
      setAnswer(describeFinding(condition, finding, titles));
      onFound(finding);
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
      <Button
        pending={pending}
        disabled={!isWhole}
        onClick={() => {
          void run();
        }}
      >
        Try it
      </Button>
      <span role="status">{answer === "" && !isWhole ? "Choose a column and enter the limits first." : answer}</span>
    </div>
  );
}
