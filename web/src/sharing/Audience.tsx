import { useState } from "react";
import { Link } from "react-router";

import { describeError } from "../api/failures";
import type { Dashboard, Named } from "../api/types";
import { useResource } from "../api/useResource";
import { nameOf } from "../dashboards/CardFrame";
import { useSession } from "../session/session";
import { Button, Icon, useToast } from "../ui";
import styles from "./sharing.module.css";

/** A connection whose data some people with an account do not see. */
interface Blind {
  connection: Named;
  /** The ids of the cards with its data. */
  cards: readonly string[];
  count: number;
  /** Only administrators learn who they are, and at most of 100. */
  people?: readonly Named[];
}

/** Who will not see which cards, before they open the address and find them empty. Administrators can change that here. */
export function Audience({ dashboard }: { dashboard: Dashboard }) {
  const { api, user } = useSession();
  const toast = useToast();
  const audience = useResource<{ connections: readonly Blind[] }>(`/api/dashboards/${dashboard.id}/audience`);
  const [pending, setPending] = useState<string>();
  const { data } = audience;
  if (data === undefined) {
    return audience.error === undefined ? null : <p className={styles.muted}>{`Who sees all cards is not known. ${describeError(audience.error)}`}</p>;
  }
  if (data.connections.length === 0) {
    return null;
  }

  async function give(connection: Named, people: readonly Named[]) {
    setPending(`${connection.id} ${people.length === 1 ? (people[0]?.id ?? "") : ""}`);
    try {
      for (const { id } of people) {
        await api.request(`/api/connections/${connection.id}/grants/${id}`, { method: "PUT", body: { access: "view" } });
      }
      toast("success", `${people.length === 1 ? (people[0]?.name ?? "") : `${String(people.length)} people`} can see the data of ${connection.name} now.`);
    } catch (error) {
      toast("error", `The access was not changed. ${describeError(error)}`);
    }
    setPending(undefined);
    audience.reload();
  }

  const titleOf = (id: string) => {
    const card = dashboard.cards.find((other) => other.id === id);
    return card === undefined ? "a card" : nameOf(card);
  };
  return (
    <ul className={styles.audience} aria-label="Who does not see all cards">
      {data.connections.map(({ connection, cards, count, people = [] }) => (
        <li key={connection.id}>
          <p>
            <Icon name="warning" size={14} />
            <span>
              <strong>{count === 1 ? "1 person" : `${count.toLocaleString("en")} people`}</strong>{` with an account ${count === 1 ? "does" : "do"} not see the data of ${connection.name}: ${cards.slice(0, 3).map(titleOf).join(", ")}${cards.length > 3 ? ` and ${String(cards.length - 3)} more` : ""}.`}
              {user.role !== "administrator" && " An administrator can give them access."}
            </span>
          </p>
          {people.length > 0 && (
            <ul>
              {people.slice(0, mostShown).map((person) => (
                <li key={person.id}>
                  <span>{person.name}</span>
                  <Button aria-label={`Give ${person.name} access to ${connection.name}`} pending={pending === `${connection.id} ${person.id}`} onClick={() => { void give(connection, [person]); }}>
                    Give access
                  </Button>
                </li>
              ))}
            </ul>
          )}
          {people.length > 1 && people.length === count && (
            <Button pending={pending === `${connection.id} `} onClick={() => { void give(connection, people); }}>{`Give all ${String(count)} access`}</Button>
          )}
          {people.length > 0 && <p className={styles.muted}>They can then open every question on {connection.name} that is not private. <Link to={`/connections/${connection.id}/access`}>See all access</Link></p>}
        </li>
      ))}
    </ul>
  );
}

/** More are on the page of the connection. */
const mostShown = 5;
