import { useEffect, useState } from "react";
import { Link } from "react-router";

import { fromElsewhere } from "../address";
import { toApiError, toFormErrors } from "../api/failures";
import type { Dashboard } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import { personalFolder } from "../app/folders";
import { guide } from "../app/guide";
import { ResourceView } from "../app/ResourceView";
import { nameOf } from "../dashboards/CardFrame";
import { inDemo } from "../demo";
import { EventsForVisitors, useEventsForVisitors } from "../events/EventsForVisitors";
import { useSession } from "../session/session";
import { Button, Checkbox, ConfirmDialog, Dialog, Form, type FormErrors, FormFields, Select, textOf } from "../ui";
import { Audience } from "./Audience";
import { CopyField } from "../app/CopyField";
import { type EmbedTheme, embedCode, linkAddress } from "./embed";
import { EmbedSection } from "./EmbedSection";
import { LinkTable } from "./LinkTable";
import styles from "./sharing.module.css";
import { isUnanswered, ShownTables, type ShownTablesAnswer } from "./ShownTables";
import { type CreatedLink, dashboardLinksPath, type DashboardSharing, dashboardTablesPath } from "./types";

interface ShareDialogProps {
  open: boolean;
  dashboard: Dashboard;
  /** Absent for people who may not make it public. */
  sharing: Resource<DashboardSharing> | undefined;
  /** Opens the choice of another folder. */
  onMove: () => void;
  onClose: () => void;
}

/** The address for people with an account, and public links for everybody else. */
export function ShareDialog({ open, dashboard, sharing, onMove, onClose }: ShareDialogProps) {
  const { user } = useSession();
  const isPrivate = dashboard.folder_id === personalFolder;
  /** The link that is shown now, for the only time. */
  const [created, setCreated] = useState<CreatedLink>();
  const isShown = created !== undefined && sharing?.data?.enabled === true && !sharing.data.private;
  return (
    <Dialog
      open={open}
      wide
      title={`Share ${dashboard.name}`}
      {...(!isShown ? {} : { loses: "The public link is not shown again. You can create a new one." })}
      onClose={() => {
        setCreated(undefined);
        onClose();
      }}
    >
      {inDemo ? (
        <NothingToShare />
      ) : (
        <section className={styles.section} aria-labelledby="share-people">
          <h3 id="share-people">People with an account</h3>
          <CopyField
            name="address"
            label="Address"
            value={window.location.href}
            hint={
              isPrivate
                ? `Only ${dashboard.owner.id === user.id ? "you" : dashboard.owner.name} and administrators can open it, because this dashboard is in a personal folder.`
                : `Everyone with an account can open it${dashboard.filters.length === 0 ? "" : ", with the filter values that you see now"}. Each person sees only the data that they have access to.`
            }
            copy="Copy address"
            copied="The address was copied."
          />
          {isPrivate && sharing !== undefined && (
            <>
              <p>To share it with others, move it to a team folder first.</p>
              <div>
                <Button icon="folder" onClick={onMove}>
                  Move to a folder
                </Button>
              </div>
            </>
          )}
          {isLocal(window.location.hostname) && (
            <p>
              This address works only on this computer. To let others open it, put Plotgres{" "}
              <a href={guide("reverse-proxy/")} target="_blank" rel="noreferrer">
                behind a reverse proxy
              </a>
              .
            </p>
          )}
          {sharing !== undefined && !isPrivate && <Audience dashboard={dashboard} />}
        </section>
      )}
      {sharing !== undefined && !inDemo && (
        <section className={styles.section} aria-labelledby="share-public">
          <h3 id="share-public">Anyone with a public link</h3>
          <ResourceView
            resource={sharing}
            loading="Loading the public links"
            failed="The public links could not be loaded"
          >
            {(data) => (
              <PublicLinks
                dashboard={dashboard}
                sharing={data}
                created={created}
                onCreated={setCreated}
                onChanged={sharing.reload}
              />
            )}
          </ResourceView>
        </section>
      )}
      {sharing !== undefined && !inDemo && open && (
        <section className={styles.section} aria-labelledby="share-embed">
          <h3 id="share-embed">People who sign in at another site</h3>
          <EmbedSection dashboard={dashboard} onChanged={sharing.reload} />
        </section>
      )}
    </Dialog>
  );
}

/** In the place of an address that would work for nobody. */
function NothingToShare() {
  return (
    <p>
      This demo runs only in your browser, so there is no address that others could open. In an installation, you copy
      the address here for people with an account, or create a public link for everyone else.{" "}
      <a href={guide("installation/")}>Install Plotgres</a>
    </p>
  );
}

const isLocal = (host: string) =>
  host === "localhost" || host.endsWith(".localhost") || host === "127.0.0.1" || host === "[::1]";

interface PublicLinksProps {
  dashboard: Dashboard;
  sharing: DashboardSharing;
  created: CreatedLink | undefined;
  /** With the new link, or undefined once it is not needed any more. */
  onCreated: (created: CreatedLink | undefined) => void;
  onChanged: () => void;
}

function PublicLinks({ dashboard, sharing, created, onCreated, onChanged }: PublicLinksProps) {
  const { user } = useSession();
  const cardName = (id: string) => {
    const card = dashboard.cards.find((other) => other.id === id);
    return card && nameOf(card);
  };
  const { enabled, links } = sharing;
  return (
    <>
      {!enabled && (
        <p>
          Public links are turned off.{" "}
          {user.role === "administrator" ? (
            <>
              You can allow them in the <Link to="/settings">settings</Link>.
            </>
          ) : (
            "An administrator can allow them in the settings."
          )}
        </p>
      )}
      {sharing.private && (
        <p>
          This dashboard is in a personal folder, so nobody can open it with a public link. Move it to a team folder
          first.
        </p>
      )}
      {enabled &&
        !sharing.private &&
        (created === undefined ? (
          <NewLink
            dashboard={dashboard}
            sharing={sharing}
            onCreated={(link) => {
              onCreated(link);
              onChanged();
            }}
          />
        ) : (
          <NewestLink
            key={created.link.id}
            created={created}
            title={created.link.card_id === null ? dashboard.name : (cardName(created.link.card_id) ?? dashboard.name)}
            canEmbed={sharing.embed_origins.length > 0}
            onDone={() => {
              onCreated(undefined);
            }}
          />
        ))}
      {links.length > 0 && (
        <LinkTable
          links={links}
          cardName={cardName}
          enabled={enabled}
          onRevoked={(id) => {
            if (id === created?.link.id) {
              onCreated(undefined);
            }
            onChanged();
          }}
        />
      )}
      {links.length === 0 && sharing.public && (
        <p className={styles.muted}>
          Someone else made a public link to this dashboard. They, the owner of the dashboard and administrators can
          revoke it.
        </p>
      )}
    </>
  );
}

const ends = [
  { value: "7", label: "After 7 days" },
  { value: "30", label: "After 30 days" },
  { value: "90", label: "After 90 days" },
  { value: "365", label: "After a year" },
  { value: "", label: "Never" },
];

/** How long a link waits for the names of its tables. A database can need longer, or not answer at all. */
const longestWait = 5000;

/** The tables of a link that somebody could make, and whether to wait for them. */
function useTablesToShow(dashboardId: string, shown: { card: string | undefined; withLists: boolean }) {
  const tables = useResource<ShownTablesAnswer>(dashboardTablesPath(dashboardId));
  const [isLate, setIsLate] = useState(false);
  useEffect(() => {
    if (tables.loading) {
      const timer = setTimeout(() => {
        setIsLate(true);
      }, longestWait);
      return () => {
        clearTimeout(timer);
      };
    }
    return undefined;
  }, [tables.loading]);
  const answer = tables.error === undefined ? tables.data : undefined;
  const isKnown = answer !== undefined && !isUnanswered(answer, shown);
  return { tables, isKnown, isWaiting: tables.loading && answer === undefined && !isLate };
}

function NewLink({
  dashboard,
  sharing,
  onCreated,
}: {
  dashboard: Dashboard;
  sharing: DashboardSharing;
  onCreated: (created: CreatedLink) => void;
}) {
  const { api } = useSession();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [chosen, setChosen] = useState("");
  const [showsLists, setShowsLists] = useState(false);
  const events = useEventsForVisitors(dashboard);
  const shown = { card: chosen === "" ? undefined : chosen, withLists: showsLists };
  const { tables, isKnown, isWaiting } = useTablesToShow(dashboard.id, shown);
  /** What was entered, while it is asked whether to go on without knowing the tables. */
  const [asked, setAsked] = useState<FormData>();
  if (isKnown && asked !== undefined) {
    setAsked(undefined); // The answer came meanwhile, and is to be read first.
  }
  const cards = dashboard.cards.filter(({ kind, status }) => kind === "question" && status === "ready");
  const cardName = (id: string) => {
    const card = cards.find((other) => other.id === id);
    return card && nameOf(card);
  };
  const fixed = sharing.fixed_filters
    .filter((filter) => (filter.card_id ?? "") === chosen && (filter.with_lists || !showsLists))
    .map(({ name }) => name);
  const blocked = sharing.blocked_cards
    .filter((card) => (chosen === "" || card.card_id === chosen) && (card.with_lists || !showsLists))
    .map(({ card_id: id }) => cardName(id) ?? "one card");

  async function create(values: FormData) {
    const [card, days] = [textOf(values, "card"), textOf(values, "expires")];
    setPending(true);
    try {
      onCreated(
        await api.request<CreatedLink>(dashboardLinksPath(dashboard.id), {
          method: "POST",
          body: {
            card_id: card === "" ? null : card,
            expires_in_days: days === "" ? null : Number(days),
            ...(values.has("showLists") ? { show_lists: true } : {}),
            ...events.sent(),
          },
        }),
      );
    } catch (error) {
      if (toApiError(error).code === "events_changed") {
        events.reload();
      }
      setErrors(toFormErrors(error, { invalid_card: "card" }));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending || isWaiting}
      errors={errors}
      onSubmit={(values) => {
        if (isKnown) {
          void create(values);
        } else {
          setAsked(values);
        }
      }}
    >
      <p>
        Anyone who has the link can see the texts and the data of these cards, including later changes. They need no
        account, and can change the filters. The link runs with your access: if you lose access to a connection, its
        cards disappear, and the link stops when no card with data is left. It also stops while the dashboard is private
        or in the archive.
      </p>
      <p>
        <strong>All columns of a table that are not hidden can be read</strong>, and a hidden one too if a visible link
        needs its value. If something must never be public, leave it out of the question. For charts, KPI cards and
        pivot tables, visitors get only the columns that are drawn.
      </p>
      <FormFields saving={pending}>
        <div className={styles.choices}>
          <Select
            name="card"
            label="Show"
            value={chosen}
            onChange={({ target }) => {
              setChosen(target.value);
            }}
            options={[
              { value: "", label: "The whole dashboard" },
              ...cards.map((card) => ({ value: card.id, label: `Only ${nameOf(card)}` })),
            ]}
          />
          <Select name="expires" label="The link ends" defaultValue="30" options={ends} />
        </div>
        {dashboard.filters.some(({ choices }) => choices !== undefined) && (
          <Checkbox
            name="showLists"
            checked={showsLists}
            onChange={({ target }) => {
              setShowsLists(target.checked);
            }}
            label="Visitors may see the lists of the filters"
            hint="A list shows all of its values, also those that no card shows, such as the names of all customers. Without it, visitors type a value, except where only the values of a list are accepted."
          />
        )}
        <EventsForVisitors choice={events} />
      </FormFields>
      {fixed.length > 0 && (
        <p>
          <strong>
            Visitors cannot change {fixed.length === 1 ? "this filter" : "these filters"}: {fixed.join(", ")}.
          </strong>{" "}
          {fixed.length === 1 ? "It takes" : "They take"} only the values of a list that the link does not show, so{" "}
          {fixed.length === 1 ? "it stays" : "they stay"} as the dashboard has {fixed.length === 1 ? "it" : "them"}.
        </p>
      )}
      {blocked.length > 0 && (
        <p>
          <strong>Visitors never see the data of {blocked.join(", ")}.</strong>{" "}
          {blocked.length === 1 ? "This card needs" : "These cards need"} a value for a filter that visitors cannot
          change and that has no default. Give the filter a default first.
        </p>
      )}
      <ShownTables resource={tables} {...shown} cardName={cardName}>
        {`The link uses these tables. People see of them what the cards${showsLists ? " and the lists" : ""} show:`}
      </ShownTables>
      <div>
        <Button type="submit" variant="primary" icon="link" pending={pending || isWaiting}>
          Create public link
        </Button>
      </div>
      <ConfirmDialog
        open={asked !== undefined}
        title="Create the link without knowing its tables?"
        confirmLabel="Create it anyway"
        onCancel={() => {
          setAsked(undefined);
        }}
        onConfirm={() => {
          setAsked(undefined);
          if (asked !== undefined) {
            void create(asked);
          }
        }}
      >
        Plotgres could not find out which tables the link exposes to people without an account. You can also wait and
        try again.
      </ConfirmDialog>
    </Form>
  );
}

const themes: { value: EmbedTheme; label: string }[] = [
  { value: "system", label: "As the device of the reader" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

/** The only time that a link is shown: the server has just its hash. */
function NewestLink({
  created: { token },
  title,
  canEmbed,
  onDone,
}: {
  created: CreatedLink;
  title: string;
  canEmbed: boolean;
  onDone: () => void;
}) {
  const { user } = useSession();
  const [theme, setTheme] = useState<EmbedTheme>("system");
  return (
    <>
      <CopyField
        name="link"
        label="Public link"
        value={linkAddress(fromElsewhere(), token)}
        hint="Copy it now. It is not shown again, but you can create a new one."
        copy="Copy link"
        copied="The link was copied."
        primary
      />
      {canEmbed ? (
        <>
          <Select
            name="theme"
            label="Colours in another site"
            value={theme}
            options={themes}
            onChange={({ target }) => {
              setTheme(themes.find(({ value }) => value === target.value)?.value ?? "system");
            }}
          />
          <CopyField
            name="code"
            label="Code for another site"
            value={embedCode(fromElsewhere(), token, title, theme)}
            hint="It works only on sites that an administrator has listed in the settings."
            copy="Copy code"
            copied="The code was copied."
            rows={6}
          />
        </>
      ) : (
        <p className={styles.muted}>
          To embed it in another site,{" "}
          {user.role === "administrator" ? (
            <>
              first list that site in the <Link to="/settings#public-links">settings</Link>.
            </>
          ) : (
            "an administrator first has to list that site in the settings."
          )}
        </p>
      )}
      <div>
        <Button onClick={onDone}>Create another link</Button>
      </div>
    </>
  );
}
