import { useState } from "react";

import { describeError } from "../api/failures";
import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { type Doubt, explainDoubt } from "../schema/publicTables";
import { Button, Icon } from "../ui";
import styles from "./sharing.module.css";

/** The tables of one connection that a public link reads. */
interface ShownConnection {
  connection: Named;
  /** Without a name for someone who may not know it. */
  tables: readonly { schema?: string; name?: string }[];
  /** `tables` are indexes of those above. */
  cards: readonly { id: string; tables: readonly number[]; doubt: Doubt; functions?: readonly string[] }[];
}

interface ShownTablesProps {
  /** What the server answers with ShownConnection for. */
  path: string;
  /** Only this card counts, if there is one. */
  card?: string | undefined;
  cardName: (id: string) => string | undefined;
  /** The sentence above the tables. */
  children: string;
}

/** Which tables a public link reads, for each connection, and whether that is all. */
export function ShownTables({ path, card, cardName, children }: ShownTablesProps) {
  const { data, error, reload } = useResource<{ connections: readonly ShownConnection[] }>(path);
  if (error !== undefined) {
    return (
      <div role="status" className={styles.tables}>
        <p>{`Plotgres does not know now which tables that are. ${describeError(error)}`}</p>
        <div><Button onClick={reload}>Try again</Button></div>
      </div>
    );
  }
  if (data === undefined) {
    return <p role="status" className={styles.muted}>Looking for the tables that it uses</p>;
  }
  const shown = data.connections
    .map((each) => ({ ...each, cards: each.cards.filter(({ id }) => card === undefined || id === card) }))
    .filter(({ cards }) => cards.length > 0);
  if (shown.length === 0) {
    return <p className={styles.muted}>It shows nothing of a table now.</p>;
  }
  return (
    <div className={styles.tables}>
      <p>{children}</p>
      <ul aria-label="Tables by connection">
        {shown.map((each) => <Connection key={each.connection.id} {...each} cardName={cardName} />)}
      </ul>
    </div>
  );
}

const mostShown = 30;

function Connection({ connection, tables, cards, cardName }: ShownConnection & { cardName: (id: string) => string | undefined }) {
  const [isWhole, setIsWhole] = useState(false);
  const used = [...new Set(cards.flatMap((card) => card.tables))].flatMap((index) => tables[index] ?? []);
  const names = used.flatMap(({ schema, name }) => (name === undefined ? [] : [schema === undefined || schema === "public" ? name : `${schema}.${name}`])).sort((a, b) => a.localeCompare(b));
  const hidden = used.length - names.length;
  const doubtful = cards.filter(({ doubt }) => doubt !== "");
  return (
    <li>
      <strong>{connection.name}</strong>
      {names.length > 0 && (
        <ul aria-label={`Tables of ${connection.name}`} className={styles.tableNames}>
          {names.slice(0, isWhole ? undefined : mostShown).map((name) => <li key={name}><code>{name}</code></li>)}
        </ul>
      )}
      {names.length > mostShown && !isWhole && <Button variant="quiet" onClick={() => { setIsWhole(true); }}>{`Show all ${names.length.toLocaleString("en")}`}</Button>}
      {hidden > 0 && (
        <p>{`${names.length > 0 ? "And " : ""}${hidden.toLocaleString("en")} ${hidden === 1 ? "table" : "tables"} whose ${hidden === 1 ? "name" : "names"} your access does not let you see.`}</p>
      )}
      {used.length === 0 && doubtful.length === 0 && <p>No tables.</p>}
      {doubtful.map(({ id, doubt, functions }) => (
        <p key={id} className={styles.doubt}>
          <Icon name="warning" size={14} />
          <span>{`There can be more: ${cardName(id) ?? "one card"} ${explainDoubt(doubt, functions)}.`}</span>
        </p>
      ))}
    </li>
  );
}
