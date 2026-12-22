import { type KeyboardEvent, useMemo, useState } from "react";
import { GridLayout, type Layout, useContainerWidth } from "react-grid-layout";
import "react-grid-layout/css/styles.css";

import { describeError, toApiError } from "../api/failures";
import type { Dashboard, Question, QuestionSummary } from "../api/types";
import { useUnsavedChanges } from "../app/useUnsavedChanges";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, Dialog, EmptyState, IconButton, Menu, MenuItem, useToast } from "../ui";
import { AddQuestionDialog } from "./AddQuestionDialog";
import { CardFrame, nameOf } from "./CardFrame";
import { type EditedCard, newQuestionCard, rebase, toDashboardInput, toEdited } from "./cards";
import { type DashboardDetails, DashboardDetailsDialog } from "./DashboardDialog";
import styles from "./DashboardEditor.module.css";
import { gap, gridColumns, rowHeight } from "./grid";
import { arrange, type Direction, freePlace, moveStep, withPlaces } from "./layout";
import { TextDialog } from "./TextDialog";
import type { CardJob, CardRun } from "./useCardRuns";

export interface DashboardEditorProps {
  dashboard: Dashboard;
  runs: ReadonlyMap<string, CardRun>;
  onRun: (jobs: readonly CardJob[]) => void;
  /** Receives the dashboard as it is saved now. */
  onSaved: (dashboard: Dashboard) => void;
  onClose: () => Promise<void> | void;
}

const gridConfig = { cols: gridColumns, rowHeight, margin: [gap, gap], containerPadding: [0, 0] } as const;
const dragConfig = { handle: "[data-drag-handle]", cancel: "[data-no-drag]" };
const resizeConfig = { handles: ["se"] } as const;

const directions: Readonly<Record<string, Direction>> = {
  ArrowLeft: "left",
  ArrowRight: "right",
  ArrowUp: "up",
  ArrowDown: "down",
};

/** Cards cannot be made too small to read, but one that already is stays. */
const toItem = ({ key, place: { x, y, width, height } }: EditedCard) => ({
  i: key,
  x,
  y,
  w: width,
  h: height,
  minW: Math.min(2, width),
  minH: Math.min(2, height),
});

/** Counts for the whole page, because the answers of cards outlive one editor. */
let addedCards = 0;

/** Arranges the cards of a dashboard. Nothing is saved until the person says so. */
export function DashboardEditor({ dashboard, runs, onRun, onSaved, onClose }: DashboardEditorProps) {
  const { api } = useSession();
  const toast = useToast();
  const [before] = useState(() => ({ details: detailsOf(dashboard), cards: arrange(dashboard.cards.map(toEdited)) }));
  const [details, setDetails] = useState(before.details);
  const [cards, setCards] = useState(before.cards);
  const [dialog, setDialog] = useState<"details" | "question" | "conflict">();
  /** The card whose text is edited, or "new". */
  const [writing, setWriting] = useState<EditedCard | "new">();
  const [saving, setSaving] = useState(false);
  const [moved, setMoved] = useState("");
  const { width, containerRef, mounted } = useContainerWidth({ measureBeforeMount: true });

  // What would be sent, because opening a dialog and moving a card back make new objects.
  const changed = useMemo(() => contentOf(details, cards) !== contentOf(before.details, before.cards), [details, cards, before]);
  const { dialog: leaving, leave } = useUnsavedChanges(changed);
  const layout = useMemo(() => cards.map(toItem), [cards]);
  const close = () => { setDialog(undefined); };

  const openUnlessSaving = (what: "details" | "question" | "text") => {
    if (saving) {
      return;
    }
    if (what === "text") {
      setWriting("new");
    } else {
      setDialog(what);
    }
  };

  const place = (next: Layout) => {
    setCards((current) =>
      withPlaces(current, ({ key }) => {
        const item = next.find(({ i }) => i === key);
        return item && { x: item.x, y: item.y, width: item.w, height: item.h };
      }),
    );
  };

  function add(make: (key: string) => EditedCard) {
    addedCards += 1;
    const card = make(`new-${String(addedCards)}`);
    setCards((current) => arrange([...current, card]));
    // It is at the end, where it can be out of sight.
    window.requestAnimationFrame(() => {
      const element = document.querySelector<HTMLElement>(`[data-card="${card.key}"]`);
      element?.scrollIntoView({ block: "center" });
      element?.querySelector<HTMLElement>("button[data-drag-handle]")?.focus({ preventScroll: true });
    });
    return card;
  }

  async function addQuestion({ id }: QuestionSummary) {
    const question = await api.request<Question>(`/api/questions/${id}`);
    close();
    const { key } = add((key) => newQuestionCard(key, question, freePlace(cards.map((card) => card.place), 6, 5)));
    // It is not on the saved dashboard yet, so it runs as a question.
    onRun([{ key, path: `/api/questions/${id}/run`, body: {} }]);
  }

  function writeText(card: EditedCard | "new", title: string, body: string) {
    setWriting(undefined);
    if (card === "new") {
      add((key) => ({
        key,
        kind: "text",
        status: "ready",
        title,
        body,
        place: freePlace(cards.map((other) => other.place), 6, 2),
      }));
      return;
    }
    setCards((current) =>
      current.map((other) => (other.key === card.key ? { ...other, title, ...(card.kind === "text" ? { body } : {}) } : other)),
    );
  }

  const remove = (key: string) => {
    setCards((current) => arrange(current.filter((card) => card.key !== key)));
    // The button that had the focus is gone.
    document.getElementById("content")?.focus({ preventScroll: true });
  };

  async function save(over?: Dashboard) {
    setSaving(true);
    try {
      const input = toDashboardInput(
        details,
        over === undefined ? cards : arrange(rebase(cards, over)),
        over?.version ?? dashboard.version,
      );
      const saved = await api.request<Dashboard>(`/api/dashboards/${dashboard.id}`, { method: "PUT", body: input });
      leave();
      // First, so that the old arrangement does not flash.
      onSaved(saved);
      await onClose();
      toast("success", `${saved.name} was saved.`);
    } catch (error) {
      setSaving(false);
      if (toApiError(error).code === "version_conflict") {
        setDialog("conflict");
      } else {
        toast("error", `The dashboard was not saved. ${describeError(error)}`);
      }
    }
  }

  async function resolveConflict(choice: "theirs" | "mine") {
    try {
      const newest = await api.request<Dashboard>(`/api/dashboards/${dashboard.id}`);
      close();
      if (choice === "mine") {
        await save(newest);
      } else {
        onSaved(newest);
      }
    } catch (error) {
      toast("error", `The newer version could not be loaded. ${describeError(error)}`);
    }
  }

  function moveWithKeys(event: KeyboardEvent, card: EditedCard) {
    const direction = directions[event.key];
    if (direction === undefined) {
      return;
    }
    event.preventDefault();
    const next = moveStep(cards, card.key, direction);
    const end = next.find(({ key }) => key === card.key)?.place;
    setCards(next);
    setMoved(
      next === cards || end === undefined
        ? `${nameOf(card)} cannot move further.`
        : `${nameOf(card)} is at column ${String(end.x + 1)}, row ${String(end.y + 1)}.`,
    );
  }

  return (
    <>
      <PageHeader
        title={details.name}
        {...(details.description === "" ? {} : { description: details.description })}
        actions={
          <>
            <Button icon="plus" aria-disabled={saving} onClick={() => { openUnlessSaving("question"); }}>Add question</Button>
            <Button icon="plus" aria-disabled={saving} onClick={() => { openUnlessSaving("text"); }}>Add text</Button>
            <Button aria-disabled={saving} onClick={() => { openUnlessSaving("details"); }}>Name and refresh</Button>
            <Button variant="quiet" onClick={() => { void onClose(); }}>Cancel</Button>
            <Button variant="primary" pending={saving} onClick={() => { void save(); }}>Save</Button>
          </>
        }
      />
      {cards.length === 0 ? (
        <EmptyState title="No cards yet">
          Add a saved question to show its answer, or a text to explain what is on the dashboard.
        </EmptyState>
      ) : (
        <p className={styles.help}>
          Drag cards by their title, or use the arrow keys on <span className={styles.name}>Move</span>. The corner changes
          the size, also with the arrow keys.
        </p>
      )}
      <div className="visually-hidden" role="status">{moved}</div>
      {/* What would change while it is saved would be lost. */}
      <div className={styles.scroller} inert={saving}>
        <div ref={containerRef} className={styles.canvas}>
          {mounted && (
            <GridLayout
              width={width}
              className={styles.grid ?? ""}
              gridConfig={gridConfig}
              dragConfig={dragConfig}
              resizeConfig={resizeConfig}
              layout={layout}
              onLayoutChange={place}
            >
              {cards.map((card) => (
                <div key={card.key} data-card={card.key} role="group" aria-label={nameOf(card)} className={styles.item}>
                  <CardFrame
                    card={card}
                    run={runs.get(card.key)}
                    heading={<span data-drag-handle className={styles.title}>{nameOf(card)}</span>}
                    actions={
                      <>
                        <IconButton
                          icon="move"
                          label={`Move ${nameOf(card)}`}
                          data-drag-handle
                          className={styles.handle}
                          onKeyDown={(event) => { moveWithKeys(event, card); }}
                        />
                        <span data-no-drag>
                          <Menu
                            label={nameOf(card)}
                            trigger={(props) => <IconButton {...props} icon="more" label={`More for ${nameOf(card)}`} />}
                          >
                            {card.status === "ready" && (
                              <MenuItem onSelect={() => { setWriting(card); }}>
                                {card.kind === "text" ? "Edit text" : "Change title"}
                              </MenuItem>
                            )}
                            <MenuItem danger onSelect={() => { remove(card.key); }}>Remove</MenuItem>
                          </Menu>
                        </span>
                      </>
                    }
                  />
                </div>
              ))}
            </GridLayout>
          )}
        </div>
      </div>
      <AddQuestionDialog open={dialog === "question"} onClose={close} onAdd={addQuestion} />
      <TextDialog card={writing} onClose={() => { setWriting(undefined); }} onSubmit={writeText} />
      <DashboardDetailsDialog
        open={dialog === "details"}
        title="Name and refresh"
        confirmLabel="Apply"
        details={details}
        onClose={close}
        onSubmit={(next) => {
          setDetails(next);
          close();
        }}
      />
      <Dialog
        open={dialog === "conflict"}
        role="alertdialog"
        title="Someone else saved a newer version"
        onClose={close}
      >
        <p>The dashboard changed after you started to edit it. Your changes are still here.</p>
        <div className={styles.choices}>
          <Button data-autofocus onClick={close}>Keep editing</Button>
          <Button onClick={() => { void resolveConflict("theirs"); }}>Discard mine and load theirs</Button>
          <Button onClick={() => { void resolveConflict("mine"); }}>Replace theirs with mine</Button>
        </div>
      </Dialog>
      {leaving}
    </>
  );
}

const contentOf = (details: DashboardDetails, cards: readonly EditedCard[]) => JSON.stringify(toDashboardInput(details, cards, 0));

const detailsOf = ({ name, description, refresh_seconds }: Dashboard): DashboardDetails => ({ name, description, refresh_seconds });
