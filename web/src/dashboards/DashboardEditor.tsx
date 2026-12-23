import { type KeyboardEvent, useEffect, useMemo, useState } from "react";
import { GridLayout, type Layout, useContainerWidth } from "react-grid-layout";
import "react-grid-layout/css/styles.css";

import { ApiError } from "../api/errors";
import { describeError, toApiError } from "../api/failures";
import type { Dashboard, Question, QuestionSummary } from "../api/types";
import { useLatest } from "../app/late";
import { useUnsavedChanges } from "../app/useUnsavedChanges";
import { dropDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { useKeepDraft } from "../session/useKeepDraft";
import { noteLostTags, withoutSameTags } from "../app/TagsField";
import { PageHeader } from "../shell/AppShell";
import { Badge, Button, Dialog, EmptyState, IconButton, Menu, MenuItem, useToast } from "../ui";
import { AddQuestionDialog } from "./AddQuestionDialog";
import { CardFrame, nameOf, withAnswer } from "./CardFrame";
import { type EditedCard, type EditedDetails, idsOf, newQuestionCard, rebase, rebaseFilters, sharedName, toDashboardInput, toEdited } from "./cards";
import { DashboardDetailsDialog } from "./DashboardDialog";
import styles from "./DashboardEditor.module.css";
import { type DashboardDraft, dashboardDraftName, toDashboardDraft } from "./draft";
import { fitted, titleOfFilter } from "./filters";
import { FiltersDialog } from "./FiltersDialog";
import { gap, gridColumns, rowHeight } from "./grid";
import { arrange, type Direction, freePlace, moveStep, withPlaces } from "./layout";
import { TextDialog } from "./TextDialog";
import type { CardJob, CardRun } from "./useCardRuns";

export interface DashboardEditorProps {
  /** The version that is changed. */
  dashboard: Dashboard;
  /** The last one that was loaded, to whose questions the answers belong. */
  newest: Dashboard;
  /** Changes that were not saved before. */
  draft?: DashboardDraft | undefined;
  runs: ReadonlyMap<string, CardRun>;
  onRun: (jobs: readonly CardJob[]) => void;
  /** Ends the runs of cards that are gone. */
  onStop: (isGone: (key: string) => boolean) => void;
  /** Receives the dashboard as it is saved now. */
  onSaved: (dashboard: Dashboard) => void;
  /** The dashboard does not exist any more. */
  onGone: () => void;
  onClose: () => Promise<void> | void;
  /** Whether people without an account see what is saved, through a public link. */
  isPublic?: boolean;
  /** Whether another site shows it to its visitors. */
  isEmbedded?: boolean;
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
const newKey = () => {
  addedCards += 1;
  return `new-${String(addedCards)}`;
};

/** Cards that are not on the saved dashboard run as questions. */
const previewsOf = (cards: readonly EditedCard[]): CardJob[] =>
  cards.flatMap(({ key, question }) =>
    question !== undefined
      ? [{ key, path: `/api/questions/${question.id}/run`, body: question.scheduled === true ? { stored: true } : {}, question }]
      : [],
  );

/** Arranges the cards of a dashboard. Nothing is saved until the person says so. */
export function DashboardEditor({ dashboard, newest, draft, runs, onRun, onStop, onSaved, onGone, onClose, isPublic = false, isEmbedded = false }: DashboardEditorProps) {
  const { api, user } = useSession();
  const toast = useToast();
  const [before] = useState(() => ({ details: detailsOf(dashboard), cards: arrange(dashboard.cards.map(toEdited)) }));
  const [details, setDetails] = useState<EditedDetails>({ ...before.details, ...draft?.details });
  const [cards, setCards] = useState<readonly EditedCard[]>(
    // New cards get other keys, because the count started again if the page was reloaded.
    () => draft?.cards.map((card) => (card.id === undefined ? { ...card, key: newKey() } : card)) ?? before.cards,
  );
  const [version] = useState(draft?.version ?? dashboard.version);
  /** Those of a draft that are not on the saved dashboard, also because someone else removed them. */
  const [restored] = useState(() => draft && cards.filter(({ id }) => !newest.cards.some((card) => card.id === id)));
  const adding = useLatest();
  const deciding = useLatest();
  const editing = useLatest();
  const [dialog, setDialog] = useState<"details" | "filters" | "question" | "conflict">();
  /** The card whose text is edited, or "new". */
  const [writing, setWriting] = useState<EditedCard | "new">();
  const [saving, setSaving] = useState(false);
  /** While the newer version is loaded, after a choice in the dialog about it. */
  const [choosing, setChoosing] = useState(false);
  const [moved, setMoved] = useState("");
  const { width, containerRef, mounted } = useContainerWidth({ measureBeforeMount: true });

  // What would be sent, because opening a dialog and moving a card back make new objects.
  const changed = useMemo(() => contentOf(details, cards) !== contentOf(before.details, before.cards), [details, cards, before]);
  const draftName = dashboardDraftName(dashboard.id);
  const forget = () => { writeDraft(user.id, draftName, undefined); };
  useKeepDraft(draftName, useMemo(() => (changed ? toDashboardDraft(details, cards, version) : undefined), [changed, details, cards, version]));
  useEffect(() => {
    if (restored !== undefined) {
      toast("success", "Your unsaved changes are back.");
      onRun(previewsOf(restored));
    }
  }, [restored, onRun, toast]);
  const { dialog: leaving, leave } = useUnsavedChanges(changed, forget);
  const layout = useMemo(() => cards.map(toItem), [cards]);
  const close = () => {
    // Closing a dialog also gives up what it was waiting for.
    adding.stop();
    deciding.stop();
    setChoosing(false);
    setDialog(undefined);
  };

  const openUnlessSaving = (what: "details" | "filters" | "question" | "text") => {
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

  function add(added: readonly EditedCard[]) {
    const [card] = added;
    if (card === undefined) {
      return;
    }
    setCards((current) => arrange([...current, ...added]));
    // It is at the end, where it can be out of sight.
    window.requestAnimationFrame(() => {
      const element = document.querySelector<HTMLElement>(`[data-card="${card.key}"]`);
      element?.scrollIntoView({ block: "center" });
      element?.querySelector<HTMLElement>("button[data-drag-handle]")?.focus({ preventScroll: true });
    });
  }

  async function addQuestions(chosen: readonly QuestionSummary[]) {
    const signal = adding.begin();
    let questions: readonly Question[];
    try {
      questions = await Promise.all(chosen.map(({ id }) => api.request<Question>(`/api/questions/${id}`, { signal })));
    } catch (error) {
      if (signal.aborted) {
        return;
      }
      throw error;
    }
    if (signal.aborted) {
      return;
    }
    close();
    const places = cards.map((card) => card.place);
    const added = questions.map((question) => {
      const free = freePlace(places, 6, 5);
      places.push(free);
      return newQuestionCard(newKey(), question, free);
    });
    add(added);
    onRun(previewsOf(added));
  }

  function writeText(card: EditedCard | "new", title: string, body: string) {
    setWriting(undefined);
    if (card === "new") {
      add([{
        key: newKey(),
        kind: "text",
        status: "ready",
        title,
        body,
        place: freePlace(cards.map((other) => other.place), 6, 2),
      }]);
      return;
    }
    setCards((current) =>
      current.map((other) => (other.key === card.key ? { ...other, title, ...(card.kind === "text" ? { body } : {}) } : other)),
    );
  }

  const remove = ({ key, id }: EditedCard) => {
    // One that is saved comes back if the changes are discarded, and needs its answer then.
    if (id === undefined) {
      onStop((other) => other === key);
    }
    setCards((current) => arrange(current.filter((card) => card.key !== key)));
    // The button that had the focus is gone.
    document.getElementById("content")?.focus({ preventScroll: true });
  };

  /** What to save, over the version that was edited or a newer one. */
  async function inputFor(over: Dashboard | undefined) {
    if (over === undefined) {
      return toDashboardInput(details, cards, version);
    }
    const filters = rebaseFilters(details, over);
    const taken = sharedName(filters);
    if (taken !== undefined) {
      throw new ApiError("filter_name_taken", `Someone else added a filter named ${taken}. Give yours another name.`);
    }
    const rebased = arrange(rebase(cards, over, details));
    const fitting = await Promise.all(rebased.map(async (card) => (card.id === undefined ? await fitted(api, card, filters) : card)));
    return toDashboardInput({ ...details, filters }, fitting, over.version);
  }

  async function save(over?: Dashboard) {
    setSaving(true);
    const signal = editing.begin();
    try {
      const input = withoutSameTags(await inputFor(over), before.details.tags);
      const saved = await api.request<Dashboard>(`/api/dashboards/${dashboard.id}`, { method: "PUT", body: input });
      if (signal.aborted) {
        // The person left, and may be anywhere by now.
        dropDraft(user.id, draftName, toDashboardDraft(details, cards, version));
        onSaved(saved);
        toast("success", `${saved.name} was saved.${noteLostTags(input.tags, saved.tags)}`);
        return;
      }
      forget();
      leave();
      // First, so that the old arrangement does not flash.
      onSaved(saved);
      await onClose();
      const lost = (input.filters ?? []).filter(({ name }) => !saved.filters.some((filter) => filter.name === name)).map(titleOfFilter);
      toast("success", `${saved.name} was saved.${noteLostTags(input.tags, saved.tags)}${lost.length === 0 ? "" : ` You cannot see or change these filters any more: ${lost.join(", ")}.`}`);
    } catch (error) {
      setSaving(false);
      if (over !== undefined) {
        // One that is not there can have been locked here, and may need another name now.
        setDetails((current) => ({
          ...current,
          ...(current.filters && { filters: current.filters.map((filter) => ({ ...filter, locked: over.filters.some(({ id, locked }) => locked && id === filter.id) })) }),
        }));
      }
      const { code } = toApiError(error);
      if (code === "version_conflict") {
        setDialog("conflict");
      } else if (code === "filter_locked" && over === undefined) {
        await takeBackLocked();
      } else {
        toast("error", `The dashboard was not saved. ${describeError(error)}`);
        leaveIfGone(error);
      }
    }
  }

  /** A filter can become locked without a newer version, because access changed. Everything else stays as it was edited. */
  async function takeBackLocked() {
    try {
      const now = await api.request<Dashboard>(`/api/dashboards/${dashboard.id}`);
      if (now.version !== version) {
        setDialog("conflict");
        return;
      }
      setDetails({ ...details, filters: rebaseFilters(details, now) });
      setCards(rebase(cards, now, details));
      toast("error", "The dashboard was not saved. A filter that you changed also acts on cards that you cannot see now, so it is as before. Save again to keep the rest.");
    } catch (error) {
      toast("error", `The dashboard was not saved. ${describeError(error)}`);
      leaveIfGone(error);
    }
  }

  /** The page then offers what was changed as a new dashboard. */
  function leaveIfGone(error: unknown) {
    if (toApiError(error).status === 404) {
      onGone();
    }
  }

  async function resolveConflict(choice: "theirs" | "mine") {
    const signal = deciding.begin();
    setChoosing(true);
    let theirs: Dashboard;
    try {
      theirs = await api.request<Dashboard>(`/api/dashboards/${dashboard.id}`, { signal });
    } catch (error) {
      if (!signal.aborted) {
        setChoosing(false);
        toast("error", `The newer version could not be loaded. ${describeError(error)}`);
        leaveIfGone(error);
      }
      return;
    }
    if (signal.aborted) {
      return;
    }
    close();
    if (choice === "mine") {
      await save(theirs);
    } else {
      forget();
      onStop((key) => !theirs.cards.some(({ id }) => id === key));
      onSaved(theirs);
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
        compact
        {...(isPublic ? { status: <Badge tone="warning">Public: everybody with the link sees what you save</Badge> }
          : isEmbedded && { status: <Badge tone="warning">In another site: its visitors see what you save</Badge> })}
        actions={
          <>
            <Button variant="quiet" onClick={() => { void onClose(); }}>Cancel</Button>
            <Button variant="primary" pending={saving} onClick={() => { void save(); }}>Save</Button>
          </>
        }
      />
      <div className={styles.tools} data-sheet="quiet">
        <Button icon="plus" aria-disabled={saving} onClick={() => { openUnlessSaving("question"); }}>Add question</Button>
        <Button icon="plus" aria-disabled={saving} onClick={() => { openUnlessSaving("text"); }}>Add text</Button>
        <Button aria-disabled={saving} onClick={() => { openUnlessSaving("filters"); }}>Filters</Button>
        <Button aria-disabled={saving} onClick={() => { openUnlessSaving("details"); }}>Name and refresh</Button>
        {cards.length > 0 && (
          <p className={styles.help}>
            Drag cards by their title, or use the arrow keys on <span className={styles.name}>Move</span>. The corner changes
            the size, also with the arrow keys.
          </p>
        )}
      </div>
      {cards.length === 0 && (
        <EmptyState title="No cards yet">
          Add a saved question to show its answer, or a text to explain what is on the dashboard.
        </EmptyState>
      )}
      <div className="visually-hidden" role="status">{moved}</div>
      {/* What would change while it is saved would be lost. */}
      <div inert={saving}>
        <div ref={containerRef}>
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
              {cards.map((edited) => withAnswer(withNewest(edited, newest), runs.get(edited.key))).map((card) => (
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
                            <MenuItem danger onSelect={() => { remove(card); }}>Remove</MenuItem>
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
      <AddQuestionDialog open={dialog === "question"} onClose={close} onAdd={addQuestions} folderId={dashboard.folder_id} />
      <TextDialog card={writing} onClose={() => { setWriting(undefined); }} onSubmit={writeText} />
      <FiltersDialog
        open={dialog === "filters"}
        filters={details.filters ?? []}
        // With the questions as they are now, because their parameters can have changed.
        // Without those that this person could not see when they began, because saving leaves these as they are.
        cards={cards.map((card) => (card.status === "ready" ? withNewest(card, newest) : card))}
        onClose={close}
        onChange={({ filters, cards: mapped }) => {
          setDetails({ ...details, filters });
          setCards((current) =>
            current.map((card) => {
              const mappings = mapped.find(({ key }) => key === card.key)?.mappings;
              return mappings === undefined || mappings === card.mappings ? card : { ...card, mappings };
            }),
          );
        }}
      />
      <DashboardDetailsDialog
        open={dialog === "details"}
        title="Name and refresh"
        confirmLabel="Apply"
        details={details}
        onClose={close}
        onSubmit={(next) => {
          setDetails({ ...details, ...next });
          close();
        }}
      />
      <Dialog
        open={dialog === "conflict"}
        role="alertdialog"
        title="Someone else saved a newer version"
        onClose={close}
      >
        <p>The dashboard changed after you started to edit it. Your changes are still here. If you replace theirs, the filters that they added stay.</p>
        <div className={styles.choices}>
          <Button data-autofocus onClick={close}>Keep editing</Button>
          <Button pending={choosing} onClick={() => { void resolveConflict("theirs"); }}>Discard mine and load theirs</Button>
          <Button pending={choosing} onClick={() => { void resolveConflict("mine"); }}>Replace theirs with mine</Button>
        </div>
      </Dialog>
      {leaving}
    </>
  );
}

/** A card with its question as it is now, because the answers are those of the newest version. */
function withNewest(card: EditedCard, { cards }: Dashboard): EditedCard {
  const now = cards.find(({ id }) => id === card.id);
  if (now === undefined) {
    return card;
  }
  const shown = { ...card, status: now.status };
  if (now.question === undefined) {
    delete shown.question;
  } else {
    shown.question = now.question;
  }
  return shown;
}

const contentOf = (details: EditedDetails, cards: readonly EditedCard[]) => JSON.stringify(toDashboardInput({ ...details, knownTags: undefined }, cards, 0));

const detailsOf = ({ name, description, refresh_seconds, tags, filters }: Dashboard): EditedDetails =>
  ({ name, description, refresh_seconds, tags, knownTags: tags, filters, known: idsOf(filters) });
