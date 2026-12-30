import { useState } from "react";
import { Link } from "react-router";

import { describeError } from "../api/failures";
import { useResource } from "../api/useResource";
import { exactTime } from "../app/time";
import { TimeAgo } from "../app/TimeAgo";
import { useSession } from "../session/session";
import { Badge, Button, ConfirmDialog, type ListColumn, ListTable, useToast } from "../ui";
import { describeEvents } from "../events/words";
import styles from "./sharing.module.css";
import { ShownTables, type ShownTablesAnswer } from "./ShownTables";
import { type ShareLink, linksPath, linkTablesPath } from "./types";

interface LinkTableProps {
  links: readonly ShareLink[];
  /** The title of the card that a link is for. */
  cardName?: (cardId: string) => string | undefined;
  /** Whether each one says of which dashboard it is. */
  isWhole?: boolean;
  /** Whether there are public links at all. If not, none of them works. */
  enabled: boolean;
  /** With the identifier of the link. */
  onRevoked: (id: string) => void;
}

const whyStopped = {
  private: "Its dashboard is private. It works again once the dashboard is shared.",
  archive: "Its dashboard is in the archive. It works again once the dashboard is restored.",
} as const;

const describeEnd = ({ expires_at }: ShareLink) =>
  expires_at === null ? "No end date" : `Until ${exactTime(expires_at)}`;

/** Public links, and what can be done about them. */
export function LinkTable({ links, cardName, isWhole = false, enabled, onRevoked }: LinkTableProps) {
  const [asked, setAsked] = useState<ShareLink>();
  const nameOf = (link: ShareLink) =>
    link.card_id === null ? "The whole dashboard" : (cardName?.(link.card_id) ?? "One card");
  const columns: ListColumn<ShareLink>[] = [
    {
      header: "Link",
      cell: (link) => (
        <>
          {isWhole && link.stopped !== "archive" ? (
            <Link to={`/dashboards/${link.dashboard.id}`}>{link.dashboard.name}</Link>
          ) : isWhole ? (
            link.dashboard.name
          ) : (
            nameOf(link)
          )}{" "}
          {link.stopped !== null ? (
            <Badge tone="warning">Stopped</Badge>
          ) : !link.works ? (
            <Badge tone="warning">Does not work</Badge>
          ) : (
            !enabled && <Badge>Turned off</Badge>
          )}
          <span className={styles.detail}>
            {isWhole && `${nameOf(link)}. `}By {link.created_by.name}, <TimeAgo time={link.created_at} />.{" "}
            {describeEnd(link)}.{link.show_lists === true && " With the lists of the filters."}
            {describeEvents(link.events)}
          </span>
          {link.stopped !== null && <span className={styles.detail}>{whyStopped[link.stopped]}</span>}
          {isWhole && link.stopped !== "archive" && <LinkTables link={link} works={link.works && enabled} />}
        </>
      ),
    },
    {
      header: "Actions",
      headerHidden: true,
      cell: (link) => (
        <Button
          onClick={() => {
            setAsked(link);
          }}
          aria-label={`Revoke the link to ${isWhole ? link.dashboard.name : nameOf(link)}`}
        >
          Revoke
        </Button>
      ),
    },
  ];
  return (
    <>
      <ListTable label="Public links" items={links} keyOf={({ id }) => id} columns={columns} />
      <RevokeDialog
        link={asked}
        onClose={() => {
          setAsked(undefined);
        }}
        onRevoked={onRevoked}
      />
    </>
  );
}

/** The databases are asked only for a link that somebody opens. */
function LinkTables({ link, works }: { link: ShareLink; works: boolean }) {
  const [open, setOpen] = useState(false);
  const tables = useResource<ShownTablesAnswer>(open ? linkTablesPath(link.id) : undefined);
  return (
    <details
      className={styles.disclosure}
      onToggle={(event) => {
        setOpen(event.currentTarget.open);
      }}
    >
      <summary>
        Tables<span className="visually-hidden"> that the link to {link.dashboard.name} uses</span>
      </summary>
      {open && (
        <ShownTables resource={tables} withLists cardName={() => undefined}>
          {works
            ? "It uses these tables. People see of them what its cards show:"
            : "It would use these tables if it worked:"}
        </ShownTables>
      )}
    </details>
  );
}

function RevokeDialog({
  link,
  onClose,
  onRevoked,
}: {
  link: ShareLink | undefined;
  onClose: () => void;
  onRevoked: (id: string) => void;
}) {
  const { api, user } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const close = () => {
    setError(undefined);
    onClose();
  };
  async function revoke(id: string) {
    setPending(true);
    try {
      await api.request(`${linksPath}/${id}`, { method: "DELETE" });
      close();
      toast("success", "The link does not work any more.");
      onRevoked(id);
    } catch (failure) {
      setError(describeError(failure));
    }
    setPending(false);
  }
  return (
    <ConfirmDialog
      open={link !== undefined}
      danger
      title="Revoke this link?"
      confirmLabel="Revoke link"
      pending={pending}
      error={error}
      onCancel={close}
      onConfirm={() => {
        if (link !== undefined) {
          void revoke(link.id);
        }
      }}
    >
      {link !== undefined && link.created_by.id !== user.id && `${link.created_by.name} made it. `}
      It stops working immediately, including on other sites that show it. This cannot be undone, but you can create a
      new link.
    </ConfirmDialog>
  );
}
