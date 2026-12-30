import { useResource } from "../api/useResource";
import { TimeAgo } from "../app/TimeAgo";
import { SqlText } from "../editor/SqlText";
import { Icon } from "../ui";
import styles from "./MaterializedView.module.css";

interface MaterializedView {
  size_bytes: number;
  /** False until it is refreshed for the first time. The database then refuses to read it. */
  populated: boolean;
  /** When the database last made its statistics, if it knows. */
  analyzed_at?: string;
  /** Only for those who may read SQL. */
  definition?: string;
}

interface Place {
  connectionId: string;
  schema: string;
  name: string;
}

const useView = ({ connectionId, schema, name }: Place) =>
  useResource<MaterializedView>(
    `/api/connections/${connectionId}/materialized-view?${new URLSearchParams({ schema, name }).toString()}`,
  );

/** Only who may write SQL, and so gets the definition, can do something with the name of a statement. */
function NotFilled({ name = "This view", definition }: { name?: string; definition: string | undefined }) {
  return (
    <p className={styles.warning}>
      <Icon name="warning" size={14} />
      <span>
        {name} has no data yet, so it cannot be asked.
        {definition !== undefined && (
          <>
            {" "}
            Someone who may change the database has to fill it with <code>REFRESH MATERIALIZED VIEW</code>.
          </>
        )}
      </span>
    </p>
  );
}

/** "8.2 MB", with units of 1024 as in PostgreSQL. */
export function sizeText(bytes: number): string {
  const units = ["bytes", "kB", "MB", "GB", "TB"];
  const power = bytes < 1024 ? 0 : Math.min(Math.floor(Math.log2(bytes) / 10), units.length - 1);
  const size = bytes / 1024 ** power;
  return `${size.toLocaleString("en", { maximumFractionDigits: power === 0 || size >= 100 ? 0 : 1 })} ${units[power] ?? ""}`;
}

/** What only the database knows about a materialized view now. The schema can be older. */
export function MaterializedViewDetails(place: Place) {
  const { data, error } = useView(place);
  if (data === undefined) {
    return <p>{error === undefined ? "Reading its size" : error.message}</p>;
  }
  return (
    <>
      {data.populated ? (
        <p>{`${sizeText(data.size_bytes)} with its indexes`}</p>
      ) : (
        <NotFilled definition={data.definition} />
      )}
      {data.populated && (
        <p>
          {data.analyzed_at === undefined ? (
            "No statistics yet, or not known when"
          ) : (
            <>
              Statistics made <TimeAgo time={data.analyzed_at} />
            </>
          )}
        </p>
      )}
      {data.definition !== undefined && (
        <details className={styles.definition}>
          <summary>Definition</summary>
          <pre tabIndex={0}>
            <SqlText text={data.definition} />
          </pre>
        </details>
      )}
    </>
  );
}

/** Warns before a question fails, and says nothing if all is well or not known. */
export function MaterializedViewWarning(place: Place) {
  const { data } = useView(place);
  return data?.populated === false ? <NotFilled name={place.name} definition={data.definition} /> : null;
}
