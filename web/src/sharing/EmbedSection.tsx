import { useState } from "react";
import { Link } from "react-router";

import { describeError, toApiError, toFormErrors } from "../api/failures";
import type { Card, Dashboard } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { TimeAgo } from "../app/TimeAgo";
import { nameOf } from "../dashboards/CardFrame";
import { EventsForVisitors, useEventsForVisitors } from "../events/EventsForVisitors";
import { useSession } from "../session/session";
import { Button, ConfirmDialog, Form, type FormErrors, FormFields, Icon, Select, textOf, useToast } from "../ui";
import { CopyField } from "../app/CopyField";
import styles from "./sharing.module.css";
import { ShownTables, type ShownTablesAnswer } from "./ShownTables";
import {
  type DashboardEmbedding,
  dashboardEmbedPath,
  dashboardTablesPath,
  type Embed,
  type EmbedFilter,
} from "./types";

type Use = "signed" | "open" | "hidden";

const uses: { value: Use; label: string }[] = [
  { value: "hidden", label: "Keep its default, and do not show it" },
  { value: "signed", label: "Signed by the other site for each visitor" },
  { value: "open", label: "Visitors can change it" },
];

const guide = "https://github.com/Sealos/plotgres/blob/master/docs/embedding.md";

/** A dashboard inside of another site, where each visitor sees only what that site signed for them. */
export function EmbedSection({ dashboard, onChanged }: { dashboard: Dashboard; onChanged: () => void }) {
  const embedding = useResource<DashboardEmbedding>(dashboardEmbedPath(dashboard.id));
  const [editing, setEditing] = useState(false);
  return (
    <ResourceView
      resource={embedding}
      loading="Loading how other sites show it"
      failed="How other sites show it could not be loaded"
    >
      {(data) => {
        const changed = (next?: DashboardEmbedding) => {
          setEditing(false);
          if (next === undefined) {
            embedding.reload();
          } else {
            embedding.replace(next);
          }
          onChanged();
        };
        return (
          <>
            <p>
              Another site shows this dashboard to people who are signed in there, and signs which rows each of them may
              see. They need no account here.{" "}
              <a href={guide} target="_blank" rel="noreferrer">
                How to build it
              </a>
            </p>
            <Obstacle data={data} />
            {data.embed !== null && !editing && (
              <Present
                dashboard={dashboard}
                data={data}
                embed={data.embed}
                onEdit={() => {
                  setEditing(true);
                }}
                onChanged={changed}
              />
            )}
            {data.enabled && !data.private && data.filters.length > 0 && (data.embed === null || editing) && (
              <Choices
                dashboard={dashboard}
                data={data}
                onSaved={changed}
                onOutdated={embedding.reload}
                {...(editing
                  ? {
                      onCancel: () => {
                        setEditing(false);
                      },
                    }
                  : {})}
              />
            )}
          </>
        );
      }}
    </ResourceView>
  );
}

/** Why it does not work for now, whatever somebody chooses here. */
function Obstacle({
  data: { enabled, private: isPrivate, filters, embed, embed_origins: sites },
}: {
  data: DashboardEmbedding;
}) {
  const { user } = useSession();
  const isAdministrator = user.role === "administrator";
  if (!enabled) {
    return (
      <p>
        This is turned off.{" "}
        {isAdministrator ? (
          <>
            You can allow it in the <Link to="/settings#embedding">settings</Link>.
          </>
        ) : (
          "An administrator can allow it in the settings."
        )}
      </p>
    );
  }
  if (isPrivate) {
    return <p>This dashboard is in a personal folder, so no other site can show it. Move it to a team folder first.</p>;
  }
  if (filters.length === 0 && embed === null) {
    return (
      <p>
        This dashboard has no filters. Add one that decides whose rows a visitor sees, such as the customer, and apply
        it to every card.
      </p>
    );
  }
  if (sites.length === 0) {
    return (
      <p>
        No site may show it in a frame yet.{" "}
        {isAdministrator ? (
          <>
            List the site in the <Link to="/settings#public-links">settings</Link>.
          </>
        ) : (
          "An administrator can list the site in the settings."
        )}
      </p>
    );
  }
  return null;
}

const list = new Intl.ListFormat("en", { type: "conjunction" });

function Present({
  dashboard,
  data,
  embed,
  onEdit,
  onChanged,
}: {
  dashboard: Dashboard;
  data: DashboardEmbedding;
  embed: Embed;
  onEdit: () => void;
  onChanged: () => void;
}) {
  const { api, user } = useSession();
  const toast = useToast();
  const [asked, setAsked] = useState(false);
  const [pending, setPending] = useState(false);
  const titleOf = (id: string | null) => data.filters.find((filter) => filter.id === id)?.title;
  const signed = embed.filters.filter((filter) => filter.signed);
  const lost = signed.filter(({ filter_id: id, hidden }) => id === null && hidden !== true);
  const lostNames = lost.flatMap(({ name }) => name ?? []);
  const open = embed.filters.flatMap((filter) =>
    filter.signed ? [] : filter.hidden === true ? ["a filter that you cannot see"] : (titleOf(filter.filter_id) ?? []),
  );

  async function remove() {
    setPending(true);
    try {
      await api.request(dashboardEmbedPath(dashboard.id), { method: "DELETE" });
      toast("success", "No other site shows it any more.");
      onChanged();
    } catch (error) {
      toast("error", `Other sites can still show it. ${describeError(error)}`);
    }
    setPending(false);
    setAsked(false);
  }

  return (
    <>
      {!embed.works && data.enabled && !data.private && (
        <p className={styles.problem}>
          <Icon name="warning" size={14} />
          <span>
            <strong>Visitors see nothing now.</strong>{" "}
            {lost.length > 0
              ? `${lostNames.length > 1 ? `The filters ${list.format(lostNames)} were deleted, and they` : `${lostNames.length === 0 ? "A filter" : `The filter ${list.format(lostNames)}`} was deleted, and it`} decided whose rows a visitor sees. Choose the filters again.`
              : `It runs with the access of ${embed.saved_by.name}, who is deactivated or no longer an editor. Save it again to let it run with yours.`}
          </span>
        </p>
      )}
      <LeftOut cards={dashboard.cards} left={embed.left_out} titleOf={titleOf} />
      <dl className={styles.facts}>
        <div>
          <dt>Signed by the other site</dt>
          <dd>
            {signed.map((filter, index) => (
              <span key={index} className={styles.detail}>
                <SignedFilter filter={filter} title={titleOf(filter.filter_id)} />
              </span>
            ))}
          </dd>
        </div>
        {(embed.events?.length ?? 0) > 0 && (
          <div>
            <dt>Visitors see these events</dt>
            <dd>{embed.events?.map(({ name }) => name).join(", ")}</dd>
          </div>
        )}
        <div>
          <dt>Visitors can change</dt>
          <dd>{open.length === 0 ? "Nothing" : list.format(open)}</dd>
        </div>
        <div>
          <dt>Runs with the access of</dt>
          <dd>
            {embed.saved_by.id === user.id ? "You" : embed.saved_by.name}. Saved <TimeAgo time={embed.saved_at} />. It
            stops when that access ends.
          </dd>
        </div>
      </dl>
      <CopyField
        name="embed"
        label="Identifier for the token"
        value={embed.id}
        hint="The other site puts it into each token as embed. On its own, it gives no access."
        copy="Copy identifier"
        copied="The identifier was copied."
      />
      <div className={styles.actions}>
        {data.enabled && !data.private && <Button onClick={onEdit}>Change</Button>}
        {embed.removable && (
          <Button
            onClick={() => {
              setAsked(true);
            }}
          >
            Stop showing it
          </Button>
        )}
      </div>
      {!embed.removable && (
        <p className={styles.muted}>
          {embed.saved_by.name}, the owner of the dashboard and administrators can stop it.
        </p>
      )}
      <ConfirmDialog
        open={asked}
        title="Stop showing it in other sites?"
        confirmLabel="Stop showing it"
        danger
        pending={pending}
        onCancel={() => {
          setAsked(false);
        }}
        onConfirm={() => {
          void remove();
        }}
      >
        Within a second, no page can load this dashboard with a token any more. A page that is already open keeps what
        it shows until it loads something again. If you allow it again, it gets a new identifier, which the other site
        has to use.
      </ConfirmDialog>
    </>
  );
}

function SignedFilter({
  filter: { name, hidden, filter_id: id },
  title,
}: {
  filter: EmbedFilter;
  title: string | undefined;
}) {
  if (hidden === true) {
    return "A filter that you cannot see";
  }
  if (name === undefined) {
    return "A filter that was deleted";
  }
  return (
    <>
      <code>{name}</code>
      {id === null ? ", deleted" : title === undefined || title === name ? "" : `, which is ${title}`}
    </>
  );
}

function LeftOut({
  cards,
  left,
  titleOf,
}: {
  cards: readonly Card[];
  left: Embed["left_out"];
  titleOf: (id: string) => string | undefined;
}) {
  if (left.length === 0) {
    return null;
  }
  return (
    <div className={styles.problem}>
      <Icon name="warning" size={14} />
      <div>
        <p>
          <strong>Visitors do not get {left.length === 1 ? "this card" : "these cards"}:</strong>
        </p>
        <ul aria-label="Cards that visitors do not get">
          {left.map(({ card_id: id, filters, has_hidden: hasHidden }) => {
            const card = cards.find((other) => other.id === id);
            return (
              <li key={id}>
                {card === undefined ? "A card" : nameOf(card)}, because{" "}
                {filters.length === 0 && hasHidden !== true
                  ? "its question is gone, or may not be shown to people without an account"
                  : `${list.format([...filters.map((filter) => titleOf(filter) ?? "a signed filter"), ...(hasHidden === true ? ["a filter that you cannot see"] : [])])} does not always act on it. It would show the rows of everybody`}
                .
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}

function Choices({
  dashboard,
  data: { filters, embed },
  onSaved,
  onOutdated,
  onCancel,
}: {
  dashboard: Dashboard;
  data: DashboardEmbedding;
  onSaved: (saved: DashboardEmbedding) => void;
  /** Something of `data` changed meanwhile. */
  onOutdated: () => void;
  onCancel?: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const tables = useResource<ShownTablesAnswer>(dashboardTablesPath(dashboard.id));
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const events = useEventsForVisitors(dashboard, embed?.events);
  const presentUse = (id: string): Use => {
    const chosen = embed?.filters.find((filter) => filter.filter_id === id);
    return chosen === undefined ? "hidden" : chosen.signed ? "signed" : "open";
  };

  async function save(values: FormData) {
    const chosen = (use: Use) => filters.map(({ id }) => id).filter((id) => textOf(values, `use-${id}`) === use);
    setPending(true);
    try {
      const saved = await api.request<DashboardEmbedding>(dashboardEmbedPath(dashboard.id), {
        method: "PUT",
        body: { signed: chosen("signed"), open: chosen("open"), ...events.sent() },
      });
      toast("success", "Saved. Other sites can show it with a token.");
      onSaved(saved);
    } catch (error) {
      if (toApiError(error).code === "events_changed") {
        events.reload();
        onOutdated(); // Also one that visitors see already can be gone.
      }
      setErrors(toFormErrors(error));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      onSubmit={(values) => {
        void save(values);
      }}
    >
      <p>
        <strong>A signed filter has to act on every card.</strong> Plotgres does not show a card without it. It cannot
        check what the SQL of a question does with the value, so try it with two customers before you share it.
      </p>
      <FormFields saving={pending}>
        <div className={styles.choices}>
          {filters.map(({ id, title }) => (
            <Select
              key={id}
              name={`use-${id}`}
              label={`Filter ${title}`}
              defaultValue={presentUse(id)}
              options={uses}
            />
          ))}
        </div>
        <EventsForVisitors choice={events} />
      </FormFields>
      <p>
        It runs with your access and stops when you lose it. In tables, visitors can read every column that is not
        hidden, and a hidden one if a visible link needs its value. They get a list of values only if it depends on
        every signed filter. Otherwise it could show them values that belong to others.
      </p>
      <ShownTables
        resource={tables}
        withLists
        cardName={(id) => {
          const card = dashboard.cards.find((other) => other.id === id);
          return card && nameOf(card);
        }}
      >
        Its cards use these tables. Visitors see of them what the cards show for the signed values:
      </ShownTables>
      <div className={styles.actions}>
        <Button type="submit" variant="primary" pending={pending}>
          {embed === null ? "Allow other sites to show it" : "Save"}
        </Button>
        {onCancel !== undefined && <Button onClick={onCancel}>Cancel</Button>}
      </div>
    </Form>
  );
}
