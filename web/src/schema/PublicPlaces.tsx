import type { ReactNode } from "react";
import { Link } from "react-router";

import { Button, Icon } from "../ui";
import { PublicLookup } from "./PublicMark";
import styles from "./PublicPlaces.module.css";
import { explainDoubt, type PublicPlace, type PublicTables } from "./publicTables";

const mostShown = 5;

function PlaceName({ dashboard, question, list }: PublicPlace) {
  const source = question !== null && <Link to={`/questions/${question.id}`}>{question.name}</Link>;
  const listName =
    list !== undefined && `the list of ${list.filter === null ? "a filter" : `the filter “${list.filter}”`}`;
  return (
    <>
      {listName === false ? (
        source === false ? (
          "A question"
        ) : (
          source
        )
      ) : source === false ? (
        listName.replace("the", "The")
      ) : (
        <>
          {source}, for {listName}
        </>
      )}
      {" on "}
      {dashboard === null ? (
        "a dashboard that you cannot see"
      ) : (
        <Link to={`/dashboards/${dashboard.id}`}>{dashboard.name}</Link>
      )}
    </>
  );
}

function Places({
  label,
  places,
  children,
}: {
  label: string;
  places: readonly PublicPlace[];
  children?: (place: PublicPlace) => ReactNode;
}) {
  return (
    <ul aria-label={label} className={styles.places}>
      {places.slice(0, mostShown).map((place, index) => (
        <li key={index}>
          <PlaceName {...place} />
          {children?.(place)}
        </li>
      ))}
      {places.length > mostShown && <li>{`and ${String(places.length - mostShown)} more`}</li>}
    </ul>
  );
}

const countLinks = ({ links }: PublicPlace) => (links === 1 ? "" : `, ${links.toLocaleString("en")} links`);

const Doubts = ({
  places,
  label = "What Plotgres cannot tell",
}: {
  places: readonly PublicPlace[];
  label?: string;
}) => (
  <Places label={label} places={places}>
    {({ doubt, functions }) => ` ${explainDoubt(doubt, functions)}`}
  </Places>
);

/** Above the tree: how many tables are used, which is also a filter, and what is not known. */
export function PublicSummary({
  tables,
  count,
  filtered,
  onFilter,
}: {
  tables: PublicTables;
  /** Of the tables in the tree. */
  count: number;
  filtered: boolean;
  onFilter: (filtered: boolean) => void;
}) {
  return (
    <>
      {count > 0 && (
        <button
          type="button"
          aria-pressed={filtered}
          className={styles.filter}
          onClick={() => {
            onFilter(!filtered);
          }}
        >
          <Icon name="public" size={14} />
          <span>{`${count.toLocaleString("en")} ${count === 1 ? "table" : "tables"} used by public links${tables.isEmbedded ? " or other sites" : ""}`}</span>
          <span className={styles.action}>{filtered ? "Show all" : "Only these"}</span>
        </button>
      )}
      {tables.state === "loading" && <PublicLookup />}
      {tables.state === "failed" && (
        <div role="status" className={styles.notice}>
          <p>{`Plotgres does not know now which tables public links use. ${tables.error ?? ""}`}</p>
          <Button variant="quiet" onClick={tables.retry}>
            Try again
          </Button>
        </div>
      )}
      {tables.state === "known" && tables.doubtful.length > 0 && (
        <details className={styles.notice}>
          <summary>Public links may use {count === 0 ? "any table" : "other tables too"}</summary>
          <Doubts places={tables.doubtful} />
        </details>
      )}
      {tables.state === "known" && tables.doubtfulEmbeds.length > 0 && (
        <details className={styles.notice}>
          <summary>Other sites may show {count === 0 ? "any table" : "other tables too"}</summary>
          <Doubts places={tables.doubtfulEmbeds} label="What Plotgres cannot tell about other sites" />
        </details>
      )}
    </>
  );
}

/** In the details of a table: where it is public, and the way there. */
export function PublicDetails({ tables, schema, name }: { tables: PublicTables; schema: string; name: string }) {
  const places = tables.placesOf(schema, name);
  const [working, paused] = [
    places.filter((place) => !place.paused && place.embedded !== true),
    places.filter((place) => place.paused),
  ];
  const embedded = places.filter((place) => !place.paused && place.embedded === true);
  const status = tables.statusOf(schema, name);
  return (
    <>
      {embedded.length > 0 && (
        <div className={styles.details}>
          <p>
            <strong>Used in a dashboard of another site.</strong> Its visitors see what these questions show for the
            values that the site signs for each of them.
          </p>
          <Places label="Dashboards of other sites that use this table" places={embedded} />
        </div>
      )}
      {working.length > 0 && (
        <div className={styles.details}>
          <p>
            <strong>Used by a public link.</strong> People without an account see what these questions
            {working.some(({ list }) => list !== undefined) && " and lists"} show, not all of its columns and rows.
          </p>
          <Places label="Public links that use this table" places={working}>
            {countLinks}
          </Places>
        </div>
      )}
      {status === "unknown" && <p>Plotgres is looking whether a public link uses it.</p>}
      {(status === "maybe" || status === "embedded-maybe") && (
        <div className={styles.details}>
          <p>
            <strong>May be used by a public link.</strong>
            {tables.state === "known"
              ? " Plotgres cannot tell what these questions read:"
              : " Plotgres does not know it now."}
          </p>
          {tables.state === "known" && <Doubts places={tables.doubtful} />}
        </div>
      )}
      {status === "maybe-embedded" && (
        <div className={styles.details}>
          <p>
            <strong>May be used in a dashboard of another site.</strong> Plotgres cannot tell what these questions read:
          </p>
          <Doubts places={tables.doubtfulEmbeds} label="What Plotgres cannot tell about other sites" />
        </div>
      )}
      {paused.length > 0 && (
        <div className={styles.details}>
          <p>Links and other sites that show nothing now would show data of it again:</p>
          <Places label="Paused links that use this table" places={paused}>
            {countLinks}
          </Places>
        </div>
      )}
    </>
  );
}
