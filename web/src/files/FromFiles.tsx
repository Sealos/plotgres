import { useResource } from "../api/useResource";
import { useSession } from "../session/session";
import styles from "./files.module.css";

/** Where something is kept in files, for whoever may change it. */
export interface ManagedPlace {
  source: string;
  /** Empty if the files do not say it. */
  repository: string;
  path: string;
}

type ManagedKind = "question" | "dashboard" | "connection" | "group";

/** From which files something comes, or undefined if from none. Without an identifier, it asks nothing, and neither for a viewer, which is also everybody who looks as somebody else. */
export function useManagedPlace(kind: ManagedKind, id: string | undefined): ManagedPlace | undefined {
  const { user } = useSession();
  const { data } = useResource<{ managed: ManagedPlace | null }>(
    id === undefined || user.role === "viewer" ? undefined : `/api/files/managed/${kind}/${id}`,
  );
  return data?.managed ?? undefined;
}

const names: Record<ManagedKind, string> = {
  question: "question",
  dashboard: "dashboard",
  connection: "connection",
  group: "group",
};

/** Says that a change here does not last. It can be saved all the same: see docs/adr/0055-content-in-files.md. */
export function FromFiles({ kind, place: { source, repository, path } }: { kind: ManagedKind; place: ManagedPlace }) {
  return (
    <p role="note" className={styles.note}>
      <strong>This {names[kind]} comes from files.</strong> Change <code>{path}</code> of{" "}
      {repository === "" ? (
        <>the source {source}</>
      ) : (
        <a href={repository} target="_blank" rel="noreferrer">
          {source}
        </a>
      )}
      . Your changes here are replaced the next time someone applies the files.
    </p>
  );
}

/** FromFiles for a page that knows only what it shows. */
export function FilesNote({ kind, id }: { kind: ManagedKind; id: string }) {
  const place = useManagedPlace(kind, id);
  return place === undefined ? null : <FromFiles kind={kind} place={place} />;
}
