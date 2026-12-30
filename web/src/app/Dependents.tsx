import type { DashboardUsage, Named, QuestionUsage } from "../api/types";
import { useResource } from "../api/useResource";
import type { NamedReference } from "./moving";

/** More items at once are not asked for one by one. */
const mostAsked = 20;
/** So many names say enough. */
const mostNamed = 5;

const namesOf = (all: readonly string[]) =>
  all.length > mostNamed + 1
    ? `${all.slice(0, mostNamed).join(", ")} and ${String(all.length - mostNamed)} others`
    : all.join(", ");
const line = (one: string, several: string, names: readonly string[]) =>
  names.length === 0 ? [] : [`${names.length === 1 ? one : several}: ${namesOf(names)}`];
const named = (items: readonly Named[]) => items.map(({ name }) => name);

const onClicks = (clicks: readonly Named[]) =>
  line("Dashboard where a click opens it", "Dashboards where a click opens it", named(clicks));

const onQuestion = ({
  dashboards,
  filters,
  questions,
  clicks,
  alerts,
  gives_events: givesEvents = false,
}: QuestionUsage): readonly string[] => [
  ...line("Dashboard", "Dashboards", named(dashboards)),
  ...line("Question that reads it", "Questions that read it", named(questions)),
  ...line(
    "Filter that has its list from it",
    "Filters that have their list from it",
    filters.map(({ name, dashboard }) => `${name} on ${dashboard.name}`),
  ),
  ...onClicks(clicks),
  ...line("Alert", "Alerts", named(alerts)),
  ...(givesEvents ? ["Events on charts, which are its rows"] : []),
];

const onDashboard = ({
  reports,
  clicks,
  public_links: links,
  embedded = false,
  visitor_events: events,
}: DashboardUsage): readonly string[] => [
  ...line("Report", "Reports", named(reports)),
  ...onClicks(clicks),
  ...(links > 0 ? [links === 1 ? "1 public link" : `${String(links)} public links`] : []),
  ...(embedded ? ["Other sites that show it"] : []),
  ...line("Event that visitors see on it", "Events that visitors see on it", named(events ?? [])),
];

/** What stops with these items, by name, for the dialog that asks. The server names only what this person may see. */
export const Dependents = ({ items }: { items: readonly NamedReference[] }) =>
  items.length > mostAsked ? (
    <p>Other things can depend on them, such as dashboards, alerts and reports. Choose fewer to see which.</p>
  ) : (
    items.map((item) => <DependentsOf key={item.id} item={item} isOnly={items.length === 1} />)
  );

function DependentsOf({ item: { kind, id, name }, isOnly }: { item: NamedReference; isOnly: boolean }) {
  const { data, error } = useResource<QuestionUsage | DashboardUsage>(`/api/${kind}s/${id}/usage`);
  if (error !== undefined) {
    return <p>{`Plotgres could not find out what depends on ${name}. ${error.message}`}</p>;
  }
  const lines = data === undefined ? [] : "reports" in data ? onDashboard(data) : onQuestion(data);
  return lines.length === 0 ? null : (
    <div>
      <p>{isOnly ? "This depends on it:" : `This depends on ${name}:`}</p>
      <ul>
        {lines.map((text) => (
          <li key={text}>{text}</li>
        ))}
      </ul>
    </div>
  );
}
