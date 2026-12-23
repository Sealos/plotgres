import { useState } from "react";

import { describeError } from "../api/failures";
import type { Named } from "../api/types";
import type { Resource } from "../api/useResource";
import { type Doubt, explainDoubt } from "../schema/publicTables";
import { Button, Icon } from "../ui";
import styles from "./sharing.module.css";

interface Reads {
  /** Indexes of the tables of the connection. */
  tables: readonly number[];
  doubt: Doubt;
  functions?: readonly string[];
}

/** The tables of one connection that a public link reads. */
interface ShownConnection {
  connection: Named;
  /** Without a name for someone who may not know it. */
  tables: readonly { schema?: string; name?: string }[];
  cards: readonly (Reads & { id: string })[];
  /** Those of the filters, with the cards on which a filter acts. */
  lists?: readonly (Reads & { filter: string; cards: readonly string[] })[];
}

export interface ShownTablesAnswer {
  connections: readonly ShownConnection[];
}

/** What of a dashboard a link shows. */
interface Shown {
  /** Only this card counts, if there is one. */
  card?: string | undefined;
  /** Whether visitors see the lists of the filters. */
  withLists: boolean;
}

interface ShownTablesProps extends Shown {
  resource: Resource<ShownTablesAnswer>;
  cardName: (id: string) => string | undefined;
  /** The sentence above the tables. */
  children: string;
}

/** What one connection contributes, with the names of what reads its tables. */
interface Part {
  connection: Named;
  names: readonly string[];
  /** How many have no name for this person. */
  hidden: number;
  doubts: readonly string[];
}

const shownOf = ({ cards, lists = [] }: ShownConnection, { card, withLists }: Shown) => ({
  cards: cards.filter(({ id }) => card === undefined || id === card),
  lists: lists.filter((list) => withLists && (card === undefined || list.cards.includes(card))),
});

/** Whether some database could not be asked about what the link shows. Then the answer says nothing. */
export const isUnanswered = ({ connections }: ShownTablesAnswer, shown: Shown) =>
  connections.some((each) => Object.values(shownOf(each, shown)).flat().some(({ doubt }) => doubt === "unavailable"));

function toPart(shown: ShownConnection, { cardName, ...which }: Shown & Pick<ShownTablesProps, "cardName">): Part | undefined {
  const { connection, tables } = shown;
  const { cards, lists } = shownOf(shown, which);
  const reading = [
    ...cards.map((each) => ({ ...each, title: cardName(each.id) ?? "one card" })),
    ...lists.map((each) => ({ ...each, title: `the list of the filter “${each.filter}”` })),
  ];
  if (reading.length === 0) {
    return undefined;
  }
  const used = [...new Set(reading.flatMap((each) => each.tables))].flatMap((index) => tables[index] ?? []);
  const names = used.flatMap(({ schema, name }) => (name === undefined ? [] : [schema === undefined || schema === "public" ? name : `${schema}.${name}`])).sort((a, b) => a.localeCompare(b));
  return {
    connection,
    names,
    hidden: used.length - names.length,
    doubts: [...new Set(reading.filter(({ doubt }) => doubt !== "").map(({ title, doubt, functions }) => `There can be more: ${title} ${explainDoubt(doubt, functions)}.`))],
  };
}

const countTables = (count: number) => `${count.toLocaleString("en")} ${count === 1 ? "table" : "tables"}`;

/** Which tables a public link reads, for each connection, and whether that is all. */
export function ShownTables({ resource: { data, error, loading, reload }, children, ...props }: ShownTablesProps) {
  const parts = (data?.connections ?? []).flatMap((each) => toPart(each, props) ?? []);
  const isKnown = data !== undefined && error === undefined;
  const count = parts.reduce((sum, { names, hidden }) => sum + names.length + hidden, 0);
  const isDoubtful = parts.some(({ doubts }) => doubts.length > 0);
  return (
    <div className={styles.tables}>
      {/* It stays in the page, so that screen readers hear each change. */}
      <p role="status">
        {error !== undefined ? `Plotgres does not know now which tables that are. ${describeError(error)}`
          : data === undefined ? "Looking for the tables that it uses"
            : parts.length === 0 ? "It shows nothing of a table now."
              : <>{children}<span className="visually-hidden">{` ${countTables(count)}${isDoubtful ? ", and there can be more" : ""}.`}</span></>}
      </p>
      {isKnown && parts.length > 0 && (
        <ul aria-label="Tables by connection">
          {parts.map((part) => <Connection key={part.connection.id} {...part} />)}
        </ul>
      )}
      {(error !== undefined || data !== undefined && isUnanswered(data, props)) && <div><Button pending={loading} onClick={reload}>Try again</Button></div>}
    </div>
  );
}

const mostShown = 30;

function Connection({ connection, names, hidden, doubts }: Part) {
  const [isWhole, setIsWhole] = useState(false);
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
        <p>{`${names.length > 0 ? "And " : ""}${countTables(hidden)} whose ${hidden === 1 ? "name" : "names"} your access does not let you see.`}</p>
      )}
      {names.length + hidden === 0 && doubts.length === 0 && <p>No tables.</p>}
      {doubts.map((doubt) => (
        <p key={doubt} className={styles.doubt}>
          <Icon name="warning" size={14} />
          <span>{doubt}</span>
        </p>
      ))}
    </li>
  );
}
