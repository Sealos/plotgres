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
  /** Indexes of the pasted lists of the connection. */
  pasted?: readonly number[];
}

/** The tables of one connection that a public link reads. */
interface ShownConnection {
  connection: Named;
  /** Without a name for someone who may not know it. */
  tables: readonly { schema?: string; name?: string }[];
  cards: readonly (Reads & { id: string })[];
  /** Those of the filters, with the cards on which a filter acts. */
  lists?: readonly (Reads & { filter: string; cards: readonly string[] })[];
  /** Pasted lists that the questions read like tables. Without a name as above. */
  pasted?: readonly { name?: string }[];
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
  /** The same for pasted lists. */
  pasted: readonly string[];
  hiddenPasted: number;
  doubts: readonly string[];
}

const shownOf = ({ cards, lists = [] }: ShownConnection, { card, withLists }: Shown) => ({
  cards: cards.filter(({ id }) => card === undefined || id === card),
  lists: lists.filter((list) => withLists && (card === undefined || list.cards.includes(card))),
});

/** Whether some database could not be asked about what the link shows. Then the answer says nothing. */
export const isUnanswered = ({ connections }: ShownTablesAnswer, shown: Shown) =>
  connections.some((each) =>
    Object.values(shownOf(each, shown))
      .flat()
      .some(({ doubt }) => doubt === "unavailable"),
  );

function toPart(
  shown: ShownConnection,
  { cardName, ...which }: Shown & Pick<ShownTablesProps, "cardName">,
): Part | undefined {
  const { connection, tables, pasted = [] } = shown;
  const { cards, lists } = shownOf(shown, which);
  const reading = [
    ...cards.map((each) => ({ ...each, title: cardName(each.id) ?? "one card" })),
    ...lists.map((each) => ({ ...each, title: `the list of the filter “${each.filter}”` })),
  ];
  if (reading.length === 0) {
    return undefined;
  }
  const used = [...new Set(reading.flatMap((each) => each.tables))].flatMap((index) => tables[index] ?? []);
  const names = used
    .flatMap(({ schema, name }) =>
      name === undefined ? [] : [schema === undefined || schema === "public" ? name : `${schema}.${name}`],
    )
    .sort((a, b) => a.localeCompare(b));
  const read = [...new Set(reading.flatMap((each) => each.pasted ?? []))].flatMap((index) => pasted[index] ?? []);
  const namesOfPasted = read.flatMap(({ name }) => name ?? []).sort((a, b) => a.localeCompare(b));
  return {
    connection,
    names,
    hidden: used.length - names.length,
    pasted: namesOfPasted,
    hiddenPasted: read.length - namesOfPasted.length,
    doubts: [
      ...new Set(
        reading
          .filter(({ doubt }) => doubt !== "")
          .map(({ title, doubt, functions }) => `There can be more: ${title} ${explainDoubt(doubt, functions)}.`),
      ),
    ],
  };
}

const countOf = (count: number, one: string) => `${count.toLocaleString("en")} ${one}${count === 1 ? "" : "s"}`;
const countTables = (count: number) => countOf(count, "table");
const unnamed = (count: number) => `whose ${count === 1 ? "name" : "names"} your access does not let you see.`;

/** Which tables a public link reads, for each connection, and whether that is all. */
export function ShownTables({ resource: { data, error, loading, reload }, children, ...props }: ShownTablesProps) {
  const parts = (data?.connections ?? []).flatMap((each) => toPart(each, props) ?? []);
  const isKnown = data !== undefined && error === undefined;
  const count = parts.reduce((sum, { names, hidden }) => sum + names.length + hidden, 0);
  const countPasted = parts.reduce((sum, { pasted, hiddenPasted }) => sum + pasted.length + hiddenPasted, 0);
  const isDoubtful = parts.some(({ doubts }) => doubts.length > 0);
  return (
    <div className={styles.tables}>
      {/* It stays in the page, so that screen readers hear each change. */}
      <p role="status">
        {error !== undefined ? (
          `Plotgres cannot tell which tables these are at the moment. ${describeError(error)}`
        ) : data === undefined ? (
          "Finding the tables that it uses"
        ) : parts.length === 0 ? (
          "It shows nothing of a table now."
        ) : (
          <>
            {children}
            <span className="visually-hidden">{` ${countTables(count)}${countPasted > 0 ? ` and ${countOf(countPasted, "lookup table")}` : ""}${isDoubtful ? ", and there can be more" : ""}.`}</span>
          </>
        )}
      </p>
      {isKnown && parts.length > 0 && (
        <ul aria-label="Tables by connection">
          {parts.map((part) => (
            <Connection key={part.connection.id} {...part} />
          ))}
        </ul>
      )}
      {(error !== undefined || (data !== undefined && isUnanswered(data, props))) && (
        <div>
          <Button pending={loading} onClick={reload}>
            Try again
          </Button>
        </div>
      )}
    </div>
  );
}

const mostShown = 30;

function Connection({ connection, names, hidden, pasted, hiddenPasted, doubts }: Part) {
  const [isWhole, setIsWhole] = useState(false);
  const valuesOf = names.length + hidden > 0 ? "And values of" : "Values of";
  return (
    <li>
      <strong>{connection.name}</strong>
      {names.length > 0 && (
        <ul aria-label={`Tables of ${connection.name}`} className={styles.tableNames}>
          {names.slice(0, isWhole ? undefined : mostShown).map((name) => (
            <li key={name}>
              <code>{name}</code>
            </li>
          ))}
        </ul>
      )}
      {names.length > mostShown && !isWhole && (
        <Button
          variant="quiet"
          onClick={() => {
            setIsWhole(true);
          }}
        >{`Show all ${names.length.toLocaleString("en")}`}</Button>
      )}
      {hidden > 0 && <p>{`${names.length > 0 ? "And " : ""}${countTables(hidden)} ${unnamed(hidden)}`}</p>}
      {names.length + hidden + pasted.length + hiddenPasted === 0 && doubts.length === 0 && <p>No tables.</p>}
      {pasted.length > 0 && (
        <>
          <p>{`${valuesOf} ${pasted.length === 1 ? "this lookup table" : "these lookup tables"}:`}</p>
          <ul aria-label={`Lookup tables of ${connection.name}`} className={styles.tableNames}>
            {pasted.map((name) => (
              <li key={name}>
                <code>{name}</code>
              </li>
            ))}
          </ul>
        </>
      )}
      {hiddenPasted > 0 && (
        <p>{`${pasted.length > 0 ? "And values of" : valuesOf} ${countOf(hiddenPasted, "lookup table")} ${unnamed(hiddenPasted)}`}</p>
      )}
      {doubts.map((doubt) => (
        <p key={doubt} className={styles.doubt}>
          <Icon name="warning" size={14} />
          <span>{doubt}</span>
        </p>
      ))}
    </li>
  );
}
