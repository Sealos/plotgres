import { useState } from "react";
import { Link } from "react-router";

import { describeError } from "../api/failures";
import type { Dashboard, Named } from "../api/types";
import { useResource } from "../api/useResource";
import { nameOf } from "../dashboards/CardFrame";
import { useSession } from "../session/session";
import { Button, Dialog, Icon, useToast } from "../ui";
import styles from "./sharing.module.css";

/** A connection whose data some people with an account do not see. */
interface Blind {
  connection: Named;
  /** The ids of the cards with its data. */
  cards: readonly string[];
  /** The ids of the filters whose list comes from it. */
  filters?: readonly string[];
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
  /** Those who all get access if that is confirmed. */
  const [asking, setAsking] = useState<{ connection: Named; people: readonly Named[] }>();
  const { data } = audience;
  if (data === undefined) {
    return audience.error === undefined ? null : (
      <p
        className={styles.muted}
      >{`Plotgres could not find out who can see all cards. ${describeError(audience.error)}`}</p>
    );
  }
  if (data.connections.length === 0) {
    return null;
  }

  async function give(connection: Named, people: readonly Named[]) {
    setPending(`${connection.id} ${people.length === 1 ? (people[0]?.id ?? "") : ""}`);
    let given = 0;
    try {
      for (const { id } of people) {
        await api.request(`/api/connections/${connection.id}/grants/${id}`, {
          method: "PUT",
          body: { access: "view" },
        });
        given++;
      }
      toast(
        "success",
        `${people.length === 1 ? (people[0]?.name ?? "") : `${String(people.length)} people`} can see the data of ${connection.name} now.`,
      );
    } catch (error) {
      toast(
        "error",
        `${given === 0 ? "Access was not changed." : `Only ${String(given)} of ${String(people.length)} people got access.`} ${describeError(error)}`,
      );
    }
    setPending(undefined);
    audience.reload();
  }

  const titleOf = (id: string) => {
    const card = dashboard.cards.find((other) => other.id === id);
    return card === undefined ? "a card" : nameOf(card);
  };
  /** Such as "have no access to Shop, so they do not see the data of Sales. They also do not get the list of City." */
  const missing = ({ connection, cards, filters = [], count }: Blind) => {
    const why = ` with an account ${count === 1 ? "has" : "have"} no access to ${connection.name}, so they do not`;
    const lists = dashboard.filters.filter(({ id }) => id !== undefined && filters.includes(id));
    const named = lists.map(({ name, label }) => (label.trim() === "" ? name : label)).join(", ");
    const only = lists.some(({ choices }) => choices?.only === true)
      ? " Where only values of the list are accepted, they have only the default."
      : " They can still type a value.";
    if (cards.length === 0) {
      return `${why} get the values to choose from in ${named}.${only}`;
    }
    const names =
      cards.slice(0, 3).map(titleOf).join(", ") + (cards.length > 3 ? ` and ${String(cards.length - 3)} more` : "");
    return `${why} see the data of ${names}.${lists.length === 0 ? "" : ` They also do not get the values to choose from in ${named}.${only}`}`;
  };
  return (
    <>
      <ul className={styles.audience} aria-label="Who cannot see all cards">
        {data.connections.map((blind) => {
          const { connection, count, people = [] } = blind;
          return (
            <li key={connection.id}>
              <p>
                <Icon name="warning" size={14} />
                <span>
                  <strong>{count === 1 ? "1 person" : `${count.toLocaleString("en")} people`}</strong>
                  {missing(blind)}
                  {user.role !== "administrator" && " An administrator can give them access."}
                </span>
              </p>
              {people.length > 0 && (
                <ul>
                  {people.slice(0, mostShown).map((person) => (
                    <li key={person.id}>
                      <span>{person.name}</span>
                      <Button
                        aria-label={`Give ${person.name} access to ${connection.name}`}
                        pending={pending === `${connection.id} ${person.id}`}
                        onClick={() => {
                          void give(connection, [person]);
                        }}
                      >
                        Give access
                      </Button>
                    </li>
                  ))}
                </ul>
              )}
              {people.length > 1 && people.length === count && (
                <Button
                  pending={pending === `${connection.id} `}
                  onClick={() => {
                    setAsking({ connection, people });
                  }}
                >{`Give all ${String(count)} access`}</Button>
              )}
              {people.length > 0 && (
                <p className={styles.muted}>
                  They can then open every question on {connection.name} that is not private.{" "}
                  <Link to={`/connections/${connection.id}/access`}>See all access</Link>
                </p>
              )}
            </li>
          );
        })}
      </ul>
      <Dialog
        open={asking !== undefined}
        title={`Give ${String(asking?.people.length ?? 0)} people access to ${asking?.connection.name ?? ""}?`}
        onClose={() => {
          setAsking(undefined);
        }}
        actions={
          <>
            <Button
              onClick={() => {
                setAsking(undefined);
              }}
            >
              Cancel
            </Button>
            <Button
              variant="primary"
              onClick={() => {
                if (asking !== undefined) {
                  void give(asking.connection, asking.people);
                }
                setAsking(undefined);
              }}
            >
              Give access
            </Button>
          </>
        }
      >
        <p>{`They can then open every question on ${asking?.connection.name ?? ""} that is not private, and not only this dashboard:`}</p>
        <ul className={styles.names} aria-label="Who gets access">
          {asking?.people.map(({ id, name }) => (
            <li key={id}>{name}</li>
          ))}
        </ul>
      </Dialog>
    </>
  );
}

/** More are on the page of the connection. */
const mostShown = 5;
