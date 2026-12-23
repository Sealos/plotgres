import { type ReactNode, useEffect, useId, useMemo, useRef, useState } from "react";

import { describeError, toApiError } from "../api/failures";
import { PagedView } from "../app/PagedView";
import { TimeAgo } from "../app/TimeAgo";
import { useSession } from "../session/session";
import { Badge, Button, ConfirmDialog, Dialog, Select, useToast } from "../ui";
import { compareLines, shorten } from "./lines";
import type { Version, VersionPage } from "./types";
import styles from "./VersionsDialog.module.css";

/** What the versions of a kind of item need. */
export interface VersionedKind<Content> {
  /** What changed from one to the other, a sentence for each. */
  differences: (before: Content, after: Content) => readonly string[];
  /** A text whose lines are compared, if there is one. */
  textOf?: (content: Content) => { name: string; text: string } | undefined;
  /** What does not come back with a version. */
  losses?: (then: Content, now: Content) => readonly string[];
}

interface VersionsProps<Content, Saved> {
  /** The address of the item in the API. */
  path: string;
  name: string;
  kind: VersionedKind<Content>;
  /** Why nothing can be restored now, for example because there are unsaved changes. */
  blocked?: string | undefined;
  /** What else somebody should know before they restore something, such as who sees it. */
  warning?: ReactNode;
  onRestored: (saved: Saved) => void;
}

/** What the server answers when a version was restored. */
interface Restored {
  version: number;
  /** What did not come back, in sentences. */
  left_out?: readonly string[];
}

/** Every saved version of a question or a dashboard, to compare and restore them. */
export function VersionsDialog<Content, Saved extends Restored>({ open, onClose, ...props }: VersionsProps<Content, Saved> & { open: boolean; onClose: () => void }) {
  return (
    <Dialog open={open} wide loses={false} title={`Versions of ${props.name}`} onClose={onClose}>
      <Versions {...props} />
    </Dialog>
  );
}

function Versions<Content, Saved extends Restored>({ path, name, kind, blocked, warning, onRestored }: VersionsProps<Content, Saved>) {
  const { api } = useSession();
  const toast = useToast();
  const [chosen, setChosen] = useState<number>();
  const [restoring, setRestoring] = useState<{ version: Version<Content>; now: Version<Content> }>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  /** Loads the list again when it goes up. */
  const [round, setRound] = useState(0);
  const [lost, setLost] = useState<readonly string[]>([]);
  /** The version whose button gets the focus when the list is there again. */
  const returnTo = useRef<number>(undefined);
  const status = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (round > 0) {
      status.current?.focus(); // The button that was pressed is gone.
    }
  }, [round]);

  async function restore(version: number, current: number) {
    setPending(true);
    setError(undefined);
    try {
      const saved = await api.request<Saved>(`${path}/versions/${String(version)}/restore`, { method: "POST", body: { version: current } });
      setRestoring(undefined);
      setChosen(undefined);
      setLost(saved.left_out ?? []);
      setRound((before) => before + 1);
      toast("success", `${name} is as in version ${String(version)} again.`);
      onRestored(saved);
    } catch (failure) {
      if (toApiError(failure).code === "version_conflict") {
        setRound((before) => before + 1); // Then the list has the newer one.
        setRestoring(undefined);
        toast("error", "Someone else saved a newer version meanwhile. Look at it first.");
      } else {
        setError(describeError(failure));
      }
    } finally {
      setPending(false);
    }
  }

  return (
    <>
      <div ref={status} role="status" tabIndex={-1} className={styles.status}>
        {round > 0 && lost.length === 0 && <span className="visually-hidden">The list is up to date.</span>}
        {lost.length > 0 && (
          <div className={styles.lost}>
            <p>Restored, but without this:</p>
            <ul>{lost.map((what, index) => <li key={index}>{what}</li>)}</ul>
          </div>
        )}
      </div>
      {blocked !== undefined && <p className={styles.note}>{blocked}</p>}
      <PagedView<VersionPage<Content>, Version<Content> & { hidden: boolean }>
        key={round}
        path={`${path}/versions`}
        itemsOf={({ versions, hidden }) => versions.map((version) => ({ ...version, hidden }))}
        loading="Loading the versions"
        failed="The versions could not be loaded"
        more="Show older ones"
      >
        {(all, complete) => {
          const [now] = all;
          const at = all.findIndex(({ version }) => version === chosen);
          const version = all[at];
          if (now === undefined) {
            return null;
          }
          const start = (next: Version<Content>) => { setError(undefined); setRestoring({ version: next, now }); };
          return (
            <>
              {version === undefined ? (
                <ol className={styles.list} aria-label="Versions">
                  {all.map((each, index) => (
                    <li key={each.version}>
                      <Heading version={each} isNow={index === 0} />
                      <Changes changes={changesOf(kind, each, all[index + 1], complete)} most={3} />
                      <span className={styles.buttons}>
                        <Button
                          ref={(button) => {
                            if (button !== null && returnTo.current === each.version) {
                              returnTo.current = undefined;
                              button.focus();
                            }
                          }}
                          variant="quiet"
                          onClick={() => { setChosen(each.version); }} aria-label={`Compare version ${String(each.version)}`}
                        >
                          Compare
                        </Button>
                        {index > 0 && blocked === undefined && (
                          <Button variant="quiet" onClick={() => { start(each); }} aria-label={`Restore version ${String(each.version)}`}>Restore</Button>
                        )}
                      </span>
                    </li>
                  ))}
                </ol>
              ) : (
                <Comparison
                  key={version.version}
                  kind={kind}
                  version={version}
                  all={all}
                  onBack={() => { returnTo.current = version.version; setChosen(undefined); }}
                  onRestore={at > 0 && blocked === undefined ? () => { start(version); } : undefined}
                />
              )}
              {complete && version === undefined && now.hidden && <p className={styles.note}>There are other versions that you cannot see, because of where they were or what they asked.</p>}
            </>
          );
        }}
      </PagedView>
      <ConfirmDialog
        open={restoring !== undefined}
        title={`Restore version ${String(restoring?.version.version ?? "")}?`}
        confirmLabel="Restore"
        pending={pending}
        error={error}
        onCancel={() => { setRestoring(undefined); }}
        onConfirm={() => {
          if (restoring !== undefined) {
            void restore(restoring.version.version, restoring.now.version);
          }
        }}
      >
        {restoring !== undefined && (
          <>
            <p>It is saved as a new version. What is there now stays in this list.</p>
            {warning}
            <Losses losses={kind.losses?.(restoring.version.content, restoring.now.content) ?? []} />
          </>
        )}
      </ConfirmDialog>
    </>
  );
}

function Losses({ losses }: { losses: readonly string[] }) {
  return losses.length === 0 ? null : (
    <>
      <p>This does not come back:</p>
      <ul>{losses.map((what, index) => <li key={index}>{what}</li>)}</ul>
    </>
  );
}

/** What a version changed, or a sentence about why nobody can say it. */
function changesOf<Content>(kind: VersionedKind<Content>, version: Version<Content>, before: Version<Content> | undefined, complete: boolean): readonly string[] {
  if (before === undefined) {
    return version.version === 1 ? ["Created"] : complete ? ["There is no earlier version to compare with"] : [];
  }
  const changes = kind.differences(before.content, version.content);
  if (changes.length === 0) {
    return ["Nothing changed that you can see"];
  }
  // Those between them are hidden, or are gone.
  return before.version === version.version - 1 ? changes : [`Since version ${String(before.version)}:`, ...changes];
}

function Heading({ version: { version, saved_at, saved_by, saved_with_token, restored_from }, isNow }: { version: Version<unknown>; isNow: boolean }) {
  return (
    <div className={styles.heading}>
      <strong>{`Version ${String(version)}`}</strong>
      {isNow && <Badge tone="success">Now</Badge>}
      <span className={styles.facts}>
        <TimeAgo time={saved_at} />
        {saved_by !== null && ` by ${saved_by.name}`}
        {saved_with_token && " with a token"}
        {restored_from !== null && `, restored from version ${String(restored_from)}`}
      </span>
    </div>
  );
}

function Changes({ changes, most = changes.length }: { changes: readonly string[]; most?: number }) {
  const shown = changes.slice(0, changes.length === most + 1 ? most + 1 : most);
  const others = changes.length - shown.length;
  return changes.length === 0 ? null : (
    <ul className={styles.changes}>
      {shown.map((change, index) => <li key={index}>{change}</li>)}
      {others > 0 && <li>{`and ${String(others)} more`}</li>}
    </ul>
  );
}

interface ComparisonProps<Content> {
  kind: VersionedKind<Content>;
  version: Version<Content>;
  all: readonly Version<Content>[];
  onBack: () => void;
  /** Absent for what is there now. */
  onRestore: (() => void) | undefined;
}

/** What is different between a version and another one, the older one first. */
function Comparison<Content>({ kind, version, all, onBack, onRestore }: ComparisonProps<Content>) {
  const [now] = all;
  const previous = all[all.findIndex((each) => each.version === version.version) + 1];
  const [otherNumber, setOther] = useState(() => (version.version === now?.version ? previous : now)?.version);
  const other = all.find((each) => each.version === otherNumber);
  const headingId = useId();
  const back = useRef<HTMLButtonElement>(null);
  useEffect(() => { back.current?.focus(); }, []);
  const [older, newer] = other === undefined || other.version > version.version ? [version, other] : [other, version];
  const changes = useMemo(() => (newer === undefined ? [] : kind.differences(older.content, newer.content)), [kind, older, newer]);
  const [before, after] = [older, newer].map((each) => (each === undefined ? undefined : kind.textOf?.(each.content)));
  return (
    <section aria-labelledby={headingId} className={styles.comparison}>
      <Button variant="quiet" className={styles.back ?? ""} onClick={onBack} ref={back}>All versions</Button>
      <div id={headingId}><Heading version={version} isNow={version.version === now?.version} /></div>
      {other === undefined ? (
        <p>There is no other version to compare it with.</p>
      ) : (
        <>
          <Select
            name="other-version"
            label="Compare with"
            value={String(other.version)}
            options={all.filter((each) => each !== version).map((each) => ({ value: String(each.version), label: `Version ${String(each.version)}${each === now ? ", as it is now" : each === previous ? ", the one before" : ""}` }))}
            onChange={(event) => { setOther(Number(event.target.value)); }}
          />
          <div aria-live="polite">
            <h3 className={styles.title}>{`From version ${String(older.version)} to version ${String(newer?.version ?? "")}`}</h3>
            {changes.length === 0 ? <p>They are the same.</p> : <Changes changes={changes} />}
          </div>
          {before !== undefined && after !== undefined && before.text !== after.text && <Lines name={after.name} before={before.text} after={after.text} />}
        </>
      )}
      {onRestore !== undefined && <div><Button variant="primary" onClick={onRestore}>{`Restore version ${String(version.version)}`}</Button></div>}
    </section>
  );
}

const marks = { same: " ", removed: "−", added: "+" };

/** The lines of a text that changed, with some around them. */
function Lines({ name, before, after }: { name: string; before: string; after: string }) {
  const lines = useMemo(() => shorten(compareLines(before, after)), [before, after]);
  return (
    <div>
      <h3 className={styles.title}>{name}</h3>
      <div className={styles.lines} role="region" aria-label={`Changed lines of the ${name}`} tabIndex={0}>
        {lines.map((line, index) =>
          typeof line === "number" ? (
            <div key={index} className={styles.gap}>{line === 1 ? "1 equal line" : `${String(line)} equal lines`}</div>
          ) : (
            <div key={index} data-kind={line.kind}>
              <span aria-hidden="true">{marks[line.kind]}</span>
              {line.kind !== "same" && <span className="visually-hidden">{line.kind === "added" ? "Added: " : "Removed: "}</span>}
              <code>{line.text === "" ? " " : line.text}</code>
            </div>
          ))}
      </div>
    </div>
  );
}
