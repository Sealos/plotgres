import { useResource } from "../api/useResource";
import { Icon, LoadingState } from "../ui";
import styles from "./pasted.module.css";
import type { ListUsage } from "./types";

const useUsage = (id: string) => useResource<ListUsage>(`/api/lists/${id}/usage`);

function Outside({ dashboards }: Pick<ListUsage, "dashboards">) {
  return dashboards.length === 0 ? null : (
    <div className={styles.warning}>
      <Icon name="warning" size={14} />
      <div>
        <p>People outside see what these dashboards make of it:</p>
        <ul>
          {dashboards.map(({ id, name, public_link: link, embedded }) => (
            <li
              key={id}
            >{`${name}, ${[link ? "with a public link" : "", embedded ? "in another site" : ""].filter((text) => text !== "").join(" and ")}`}</li>
          ))}
        </ul>
      </div>
    </div>
  );
}

/** Says before a list is replaced who else sees the new rows. */
export function SeenOutside({ id }: { id: string }) {
  const { data, error } = useUsage(id);
  if (error !== undefined) {
    return <p>{`Plotgres could not find out whether people outside see it. ${error.message}`}</p>;
  }
  return data === undefined ? null : <Outside dashboards={data.dashboards} />;
}

/** What stops without the list, by name. The server names only what this person may see. */
export function UsedBy({ id }: { id: string }) {
  const { data, error } = useUsage(id);
  if (error !== undefined) {
    return <p>{`Plotgres could not find out which questions use it. ${error.message}`}</p>;
  }
  if (data === undefined) {
    return <LoadingState>Looking for questions that use it</LoadingState>;
  }
  return (
    <>
      {data.questions.length === 0 ? (
        <p>No question that you can see uses it.</p>
      ) : (
        <>
          <p>These questions use it, and will stop:</p>
          <ul>
            {data.questions.map(({ id: question, name, gives_events: givesEvents }) => (
              <li key={question}>{givesEvents ? `${name}, with the events on charts, which are its rows` : name}</li>
            ))}
          </ul>
        </>
      )}
      <Outside dashboards={data.dashboards} />
    </>
  );
}
