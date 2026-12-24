import type { QuestionUsage } from "../api/types";
import { useResource } from "../api/useResource";

/** More questions at once are not asked for one by one. */
const mostAsked = 20;

/** Which filters lose their list with these questions, for the dialog that asks. */
export const ListNote = ({ questions }: { questions: readonly { id: string; name: string }[] }) => (questions.length > mostAsked
  ? <p>If one of the questions gives the list of a filter, that has no list until then.</p>
  : questions.map((question) => <ListsOf key={question.id} question={question} />));

function ListsOf({ question: { id, name } }: { question: { id: string; name: string } }) {
  const { data, error } = useResource<QuestionUsage>(`/api/questions/${id}/usage`);
  if (error !== undefined) {
    return <p>{`Plotgres could not find out whether a filter has its list from ${name}. ${error.message}`}</p>;
  }
  if (data === undefined || data.filters.length === 0) {
    return null;
  }
  const filters = data.filters.map((filter) => `${filter.name} on ${filter.dashboard.name}`).join(", ");
  return <p>{`${name} gives the list of ${data.filters.length === 1 ? "a filter" : "these filters"}, which ${data.filters.length === 1 ? "has" : "have"} no list until then: ${filters}.`}</p>;
}
