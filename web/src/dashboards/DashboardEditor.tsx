import { type KeyboardEvent, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { GridLayout, type Layout, type LayoutItem, useContainerWidth } from "react-grid-layout";
import "react-grid-layout/css/styles.css";

import { ApiError } from "../api/errors";
import { describeError, toApiError } from "../api/failures";
import type { Dashboard, Question, QuestionSummary, TextFormat } from "../api/types";
import { useLatest } from "../app/late";
import { useUnsavedChanges } from "../app/useUnsavedChanges";
import { FilesNote } from "../files/FromFiles";
import { dropDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { useKeepDraft } from "../session/useKeepDraft";
import { noteLostTags, withoutSameTags } from "../app/TagsField";
import { PageHeader } from "../shell/AppShell";
import { Badge, Button, Dialog, EmptyState, IconButton, Menu, MenuGroup, MenuItem, useToast } from "../ui";
import { AddQuestionDialog } from "./AddQuestionDialog";
import { CardFrame, nameOf, withAnswer } from "./CardFrame";
import {
  arrangeCards,
  type EditedCard,
  type EditedDetails,
  idsOf,
  newQuestionCard,
  rebase,
  rebaseFilters,
  sharedName,
  toDashboardInput,
  toEdited,
} from "./cards";
import { ClickDialog } from "./ClickDialog";
import { DashboardDetailsDialog } from "./DashboardDialog";
import styles from "./DashboardEditor.module.css";
import { DashboardTabs } from "./DashboardTabs";
import { type DashboardDraft, dashboardDraftName, toDashboardDraft } from "./draft";
import { fitAll, titleOfFilter } from "./filters";
import { FiltersDialog } from "./FiltersDialog";
import { gap, gridColumns, rowHeight } from "./grid";
import { type Direction, freePlace, moveStep, withPlaces } from "./layout";
import { TabDialog, type TabTask } from "./TabDialog";
import { type EditedTab, newTabKey, tabFor, toEditedTabs } from "./tabs";
import { TextDialog } from "./TextDialog";
import type { CardJob, CardRun } from "./useCardRuns";
import { resultOf } from "../workspace/execution";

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
  /** With the saved tab that is open. */
  onClose: (tab: string | undefined) => Promise<void> | void;
  /** The saved tab that is open at first. */
  tab?: string | undefined;
  /** Receives the ids of the saved cards on the tab that is open. Only these need answers. */
  onShow?: (ids: ReadonlySet<string>) => void;
  /** Whether people without an account see what is saved, through a public link. */
  isPublic?: boolean;
  /** Whether another site shows it to its visitors. */
  isEmbedded?: boolean;
}

/** The rows that a new text probably needs. Three lines fit into one. */
const heightOf = (text: string) =>
  Math.min(8, 1 + Math.ceil(text.split("\n").reduce((lines, line) => lines + 1 + Math.floor(line.length / 80), 0) / 3));

const noTabs: readonly EditedTab[] = [];
/** As many as the server takes. */
const mostTabs = 20;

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
      ? [
          {
            key,
            path: `/api/questions/${question.id}/run`,
            body: question.scheduled === true ? { stored: true } : {},
            question,
          },
        ]
      : [],
  );

/** Arranges the cards of a dashboard. Nothing is saved until the person says so. */
export function DashboardEditor({
  dashboard,
  newest,
  draft,
  runs,
  onRun,
  onStop,
  onSaved,
  onGone,
  onClose,
  tab: firstTab,
  onShow,
  isPublic = false,
  isEmbedded = false,
}: DashboardEditorProps) {
  const { api, user } = useSession();
  const toast = useToast();
  const [before] = useState(() => ({
    details: detailsOf(dashboard),
    cards: arrangeCards(dashboard.cards.map(toEdited)),
  }));
  const [details, setDetails] = useState<EditedDetails>({ ...before.details, ...draft?.details });
  const [cards, setCards] = useState<readonly EditedCard[]>(
    // New cards get other keys, because the count started again if the page was reloaded.
    () => draft?.cards.map((card) => (card.id === undefined ? { ...card, key: newKey() } : card)) ?? before.cards,
  );
  const [version] = useState(draft?.version ?? dashboard.version);
  const tabs = details.tabs ?? noTabs;
  const [chosenTab, setChosenTab] = useState(firstTab);
  const open = tabFor(tabs, chosenTab);
  const [tabTask, setTabTask] = useState<TabTask>();
  const onOpen = useMemo(
    () => cards.filter((card) => tabFor(tabs, card.tab)?.key === open?.key),
    [cards, tabs, open?.key],
  );
  /** Those of a draft that are not on the saved dashboard, also because someone else removed them. */
  const [restored] = useState(() => draft && cards.filter(({ id }) => !newest.cards.some((card) => card.id === id)));
  const adding = useLatest();
  const deciding = useLatest();
  const editing = useLatest();
  const [dialog, setDialog] = useState<"details" | "filters" | "question" | "conflict">();
  /** The card whose text is edited, or "new". */
  const [writing, setWriting] = useState<EditedCard | "new">();
  /** The card for which somebody chooses what a click does. */
  const [clicking, setClicking] = useState<EditedCard>();
  const [saving, setSaving] = useState(false);
  /** While the newer version is loaded, after a choice in the dialog about it. */
  const [choosing, setChoosing] = useState(false);
  const [moved, setMoved] = useState("");
  const { width, containerRef, mounted } = useContainerWidth({ measureBeforeMount: true });

  // What would be sent, because opening a dialog and moving a card back make new objects.
  const changed = useMemo(
    () => contentOf(details, cards) !== contentOf(before.details, before.cards),
    [details, cards, before],
  );
  const draftName = dashboardDraftName(dashboard.id);
  const forget = () => {
    writeDraft(user.id, draftName, undefined);
  };
  useKeepDraft(
    draftName,
    useMemo(
      () => (changed ? toDashboardDraft(details, cards, version) : undefined),
      [changed, details, cards, version],
    ),
  );
  useEffect(() => {
    if (restored !== undefined) {
      toast("success", "Your unsaved changes are back.");
    }
  }, [restored, toast]);
  /** Those of them that ran, once their tab was open. */
  const previewed = useRef(new Set<string>());
  useEffect(() => {
    const due = (restored ?? []).filter(
      ({ key }) => !previewed.current.has(key) && onOpen.some((card) => card.key === key),
    );
    if (due.length > 0) {
      due.forEach(({ key }) => previewed.current.add(key));
      onRun(previewsOf(due));
    }
  }, [restored, onOpen, onRun]);
  const shown = onOpen.flatMap(({ id }) => id ?? []).join(" ");
  useEffect(() => {
    onShow?.(new Set(shown.split(" ")));
  }, [onShow, shown]);
  const { dialog: leaving, leave } = useUnsavedChanges(changed, forget);
  const layout = useMemo(() => onOpen.map(toItem), [onOpen]);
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
    setCards((current) => arrangeCards([...current, ...added.map((other) => ({ ...other, tab: open?.key }))]));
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
    const places = onOpen.map((card) => card.place);
    const added = questions.map((question) => {
      const free = freePlace(places, 6, 5);
      places.push(free);
      return newQuestionCard(newKey(), question, free);
    });
    add(added);
    onRun(previewsOf(added));
  }

  function writeText(card: EditedCard | "new", title: string, body: string, format: TextFormat) {
    setWriting(undefined);
    if (card === "new") {
      add([
        {
          key: newKey(),
          kind: "text",
          status: "ready",
          title,
          body,
          format,
          place: freePlace(
            onOpen.map((other) => other.place),
            6,
            heightOf(body),
          ),
        },
      ]);
      return;
    }
    setCards((current) =>
      current.map((other) =>
        other.key === card.key ? { ...other, title, ...(card.kind === "text" ? { body, format } : {}) } : other,
      ),
    );
  }

  const remove = ({ key, id }: EditedCard) => {
    // One that is saved comes back if the changes are discarded, and needs its answer then.
    if (id === undefined) {
      onStop((other) => other === key);
    }
    setCards((current) => arrangeCards(current.filter((card) => card.key !== key)));
    // The button that had the focus is gone.
    document.getElementById("content")?.focus({ preventScroll: true });
  };

  /** Puts cards below what is on another tab. */
  const movedTo = (
    all: readonly EditedCard[],
    isMoved: (card: EditedCard) => boolean,
    to: string | undefined,
  ): readonly EditedCard[] => {
    const end = Math.max(
      0,
      ...all
        .filter((card) => tabFor(tabs, card.tab)?.key === to && !isMoved(card))
        .map(({ place: { y, height } }) => y + height),
    );
    return arrangeCards(
      all.map((card) => (isMoved(card) ? { ...card, tab: to, place: { ...card.place, y: card.place.y + end } } : card)),
    );
  };

  function addTab(name: string, first: string | undefined) {
    setTabTask(undefined);
    const known = first === undefined ? tabs : [{ key: newTabKey(tabs), name: first }];
    const added = { key: newTabKey(known), name };
    const [home = added] = known;
    setDetails({ ...details, tabs: [...known, added] });
    if (tabs.length === 0) {
      setCards(cards.map((card) => ({ ...card, tab: home.key })));
    }
    setChosenTab(added.key);
  }

  function removeTab(gone: EditedTab, to: EditedTab | undefined) {
    setTabTask(undefined);
    const isOn = (card: EditedCard) => tabFor(tabs, card.tab)?.key === gone.key;
    const left = tabs.filter(({ key }) => key !== gone.key);
    setDetails({ ...details, tabs: left });
    if (to !== undefined || left.length === 0) {
      setCards(movedTo(cards, isOn, to?.key));
    } else {
      const lost = cards.filter((card) => isOn(card) && card.id === undefined).map(({ key }) => key);
      onStop((key) => lost.includes(key));
      setCards(cards.filter((card) => !isOn(card)));
    }
    setChosenTab(to?.key);
    document.getElementById("content")?.focus({ preventScroll: true });
  }

  const askToRemove = (tab: EditedTab) => {
    // The cards of the last tab stay, and an empty one takes nothing with it.
    if (tabs.length === 1 || onOpen.length === 0) {
      removeTab(tab, undefined);
    } else {
      setTabTask({ does: "remove", tab });
    }
  };

  const shiftTab = (tab: EditedTab, by: -1 | 1) => {
    const next = tabs.filter(({ key }) => key !== tab.key);
    next.splice(tabs.indexOf(tab) + by, 0, tab);
    setDetails({ ...details, tabs: next });
    setMoved(`${tab.name} is tab ${String(next.indexOf(tab) + 1)} of ${String(next.length)}.`);
  };

  /** What to save, over the version that was edited or a newer one. */
  async function inputFor(over: Dashboard | undefined) {
    if (over === undefined) {
      return { sent: toDashboardInput(details, cards, version), note: "" };
    }
    const filters = rebaseFilters(details, over);
    const taken = sharedName(filters);
    if (taken !== undefined) {
      throw new ApiError("filter_name_taken", `Someone else added a filter named ${taken}. Give yours another name.`);
    }
    const rebased = arrangeCards(rebase(cards, over, details));
    const fitting = await fitAll(api, rebased, filters);
    return { sent: toDashboardInput({ ...details, filters }, fitting.cards, over.version), note: fitting.note };
  }

  async function save(over?: Dashboard) {
    setSaving(true);
    const signal = editing.begin();
    try {
      const { sent, note } = await inputFor(over);
      const input = withoutSameTags(sent, before.details.tags);
      const saved = await api.request<Dashboard>(`/api/dashboards/${dashboard.id}`, { method: "PUT", body: input });
      if (signal.aborted) {
        // The person left, and may be anywhere by now.
        dropDraft(user.id, draftName, toDashboardDraft(details, cards, version));
        onSaved(saved);
        toast("success", `${saved.name} was saved.${note}${noteLostTags(input.tags, saved.tags)}`);
        return;
      }
      forget();
      leave();
      // First, so that the old arrangement does not flash.
      onSaved(saved);
      await onClose(saved.tabs?.find(({ name }) => name === open?.name)?.id);
      const lost = (input.filters ?? [])
        .filter(({ name }) => !saved.filters.some((filter) => filter.name === name))
        .map(titleOfFilter);
      toast(
        "success",
        `${saved.name} was saved.${note}${noteLostTags(input.tags, saved.tags)}${lost.length === 0 ? "" : ` You cannot see or change these filters any more: ${lost.join(", ")}.`}`,
      );
    } catch (error) {
      setSaving(false);
      if (over !== undefined) {
        // One that is not there can have been locked here, and may need another name now.
        setDetails((current) => ({
          ...current,
          ...(current.filters && {
            filters: current.filters.map((filter) => ({
              ...filter,
              locked: over.filters.some(({ id, locked }) => locked && id === filter.id),
            })),
          }),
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
      toast(
        "error",
        "The dashboard was not saved. A filter that you changed also acts on cards that you cannot see now, so it is as before. Save again to keep the rest.",
      );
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
    const next = moveStep(onOpen, card.key, direction);
    const end = next.find(({ key }) => key === card.key)?.place;
    setCards(withPlaces(cards, ({ key }) => next.find((other) => other.key === key)?.place));
    setMoved(
      next === onOpen || end === undefined
        ? `${nameOf(card)} cannot move further.`
        : `${nameOf(card)} is at column ${String(end.x + 1)}, row ${String(end.y + 1)}.`,
    );
  }

  /** Says the new size of a card, after the keys or the pointer have changed it. */
  function sayResized(before: LayoutItem | null, after: LayoutItem | null) {
    const card = cards.find(({ key }) => key === after?.i);
    if (card === undefined || before === null || after === null || (before.w === after.w && before.h === after.h)) {
      return;
    }
    const count = (number: number, one: string) => `${String(number)} ${one}${number === 1 ? "" : "s"}`;
    setMoved(`${nameOf(card)} is ${count(after.w, "column")} wide and ${count(after.h, "row")} high.`);
  }

  const inTabs = (content: ReactNode) =>
    open === undefined ? (
      content
    ) : (
      <DashboardTabs
        tabs={tabs}
        selected={open.key}
        onSelect={setChosenTab}
        aside={
          <>
            <Menu
              label={open.name}
              trigger={(props) => <IconButton {...props} icon="more" label={`More for the tab ${open.name}`} />}
            >
              <MenuItem
                onSelect={() => {
                  setTabTask({ does: "rename", tab: open });
                }}
              >
                Rename
              </MenuItem>
              {tabs[0] !== open && (
                <MenuItem
                  onSelect={() => {
                    shiftTab(open, -1);
                  }}
                >
                  Move to the left
                </MenuItem>
              )}
              {tabs.at(-1) !== open && (
                <MenuItem
                  onSelect={() => {
                    shiftTab(open, 1);
                  }}
                >
                  Move to the right
                </MenuItem>
              )}
              <MenuItem
                danger
                onSelect={() => {
                  askToRemove(open);
                }}
              >
                Remove
              </MenuItem>
            </Menu>
            {tabs.length < mostTabs && (
              <IconButton
                icon="plus"
                label="Add a tab"
                onClick={() => {
                  setTabTask({ does: "add" });
                }}
              />
            )}
          </>
        }
      >
        {content}
      </DashboardTabs>
    );

  return (
    <>
      <PageHeader
        title={details.name}
        {...(details.description === "" ? {} : { description: details.description })}
        compact
        {...(isPublic
          ? { status: <Badge tone="warning">Public: everyone with the link sees what you save</Badge> }
          : isEmbedded && { status: <Badge tone="warning">In another site: its visitors see what you save</Badge> })}
        actions={
          <>
            <Button
              variant="quiet"
              onClick={() => {
                void onClose(open?.id);
              }}
            >
              Cancel
            </Button>
            <Button
              variant="primary"
              pending={saving}
              onClick={() => {
                void save();
              }}
            >
              Save
            </Button>
          </>
        }
      />
      <FilesNote kind="dashboard" id={dashboard.id} />
      <div className={styles.tools} data-sheet="quiet">
        <Button
          icon="plus"
          aria-disabled={saving}
          onClick={() => {
            openUnlessSaving("question");
          }}
        >
          Add question
        </Button>
        <Button
          icon="plus"
          aria-disabled={saving}
          onClick={() => {
            openUnlessSaving("text");
          }}
        >
          Add text
        </Button>
        {tabs.length === 0 && (
          <Button
            icon="plus"
            aria-disabled={saving}
            onClick={() => {
              if (!saving) {
                setTabTask({ does: "add" });
              }
            }}
          >
            Add tab
          </Button>
        )}
        <Button
          aria-disabled={saving}
          onClick={() => {
            openUnlessSaving("filters");
          }}
        >
          Filters
        </Button>
        <Button
          aria-disabled={saving}
          onClick={() => {
            openUnlessSaving("details");
          }}
        >
          Name and refresh
        </Button>
        {onOpen.length > 0 && (
          <p className={styles.help}>
            <span className={styles.byKeys}>
              Drag cards by their title, or use the arrow keys on <span className={styles.name}>Move</span>. The corner
              changes the size, also with the arrow keys.
            </span>
            <span className={styles.byTouch}>
              Drag a card by its title to move it, and by its corner to change its size. On a phone, the dashboard shows
              one card below the other.
            </span>
          </p>
        )}
      </div>
      <div className="visually-hidden" role="status">
        {moved}
      </div>
      {/* What would change while it is saved would be lost. */}
      <div inert={saving}>
        {/* It stays while tabs open, because its width is measured once. */}
        <div ref={containerRef} />
        {inTabs(
          <>
            {onOpen.length === 0 && (
              <EmptyState title="No cards yet">
                Add a saved question to show its result, or a text to explain what is on the dashboard.
              </EmptyState>
            )}
            {mounted && (
              <GridLayout
                key={open?.key}
                width={width}
                className={styles.grid ?? ""}
                gridConfig={gridConfig}
                dragConfig={dragConfig}
                resizeConfig={resizeConfig}
                layout={layout}
                onLayoutChange={place}
                onResizeStop={(_, before, after) => {
                  sayResized(before, after);
                }}
              >
                {onOpen
                  .map((edited) => withAnswer(withNewest(edited, newest), runs.get(edited.key)))
                  .map((card) => (
                    <div
                      key={card.key}
                      data-card={card.key}
                      role="group"
                      aria-label={nameOf(card)}
                      className={styles.item}
                    >
                      <CardFrame
                        card={card}
                        run={runs.get(card.key)}
                        heading={
                          <span data-drag-handle className={styles.title}>
                            {nameOf(card)}
                          </span>
                        }
                        actions={
                          <>
                            <IconButton
                              icon="move"
                              label={`Move ${nameOf(card)}`}
                              data-drag-handle
                              className={styles.handle}
                              onKeyDown={(event) => {
                                moveWithKeys(event, card);
                              }}
                            />
                            <span data-no-drag>
                              <Menu
                                label={nameOf(card)}
                                trigger={(props) => (
                                  <IconButton {...props} icon="more" label={`More for ${nameOf(card)}`} />
                                )}
                              >
                                {card.status === "ready" && (
                                  <MenuItem
                                    onSelect={() => {
                                      setWriting(card);
                                    }}
                                  >
                                    {card.kind === "text" ? "Edit text" : "Change title"}
                                  </MenuItem>
                                )}
                                {card.status === "ready" && card.kind === "question" && (
                                  <MenuItem
                                    onSelect={() => {
                                      setClicking(card);
                                    }}
                                  >
                                    What a click does
                                  </MenuItem>
                                )}
                                {tabs.length > 1 && (
                                  <MenuGroup label="Move to the tab">
                                    {tabs
                                      .filter(({ key }) => key !== open?.key)
                                      .map(({ key, name }) => (
                                        <MenuItem
                                          key={key}
                                          onSelect={() => {
                                            setCards(movedTo(cards, (other) => other.key === card.key, key));
                                            setMoved(`${nameOf(card)} is on the tab ${name} now.`);
                                          }}
                                        >
                                          {name}
                                        </MenuItem>
                                      ))}
                                  </MenuGroup>
                                )}
                                <MenuItem
                                  danger
                                  onSelect={() => {
                                    remove(card);
                                  }}
                                >
                                  Remove
                                </MenuItem>
                              </Menu>
                            </span>
                          </>
                        }
                      />
                    </div>
                  ))}
              </GridLayout>
            )}
          </>,
        )}
      </div>
      <TabDialog
        task={tabTask}
        tabs={tabs}
        cards={onOpen.length}
        onClose={() => {
          setTabTask(undefined);
        }}
        onAdd={addTab}
        onRemove={removeTab}
        onRename={(tab, name) => {
          setTabTask(undefined);
          setDetails({ ...details, tabs: tabs.map((other) => (other.key === tab.key ? { ...other, name } : other)) });
        }}
      />
      <AddQuestionDialog
        open={dialog === "question"}
        onClose={close}
        onAdd={addQuestions}
        folderId={dashboard.folder_id}
      />
      <TextDialog
        card={writing}
        onClose={() => {
          setWriting(undefined);
        }}
        onSubmit={writeText}
      />
      <FiltersDialog
        open={dialog === "filters"}
        unsaved={changed}
        filters={details.filters ?? []}
        // With the questions as they are now, because their parameters can have changed.
        // Without those that this person could not see when they began, because saving leaves these as they are.
        cards={cards.map((card) => (card.status === "ready" ? withNewest(card, newest) : card))}
        onClose={close}
        onChange={({ filters, cards: mapped }) => {
          setDetails({ ...details, filters });
          setCards((current) =>
            current.map((card) => {
              const { mappings, newClick } = mapped.find(({ key }) => key === card.key) ?? {};
              const next = mappings === undefined || mappings === card.mappings ? card : { ...card, mappings };
              return newClick === undefined || newClick === card.newClick ? next : { ...next, newClick };
            }),
          );
        }}
      />
      <ClickDialog
        card={clicking}
        filters={details.filters ?? []}
        columns={
          clicking === undefined ? undefined : resultOf(runs.get(clicking.key)?.execution ?? { state: "idle" })?.columns
        }
        onClose={() => {
          setClicking(undefined);
        }}
        onChange={({ key }, click) => {
          setCards((current) => current.map((card) => (card.key === key ? { ...card, newClick: click } : card)));
          setClicking(undefined);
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
        <p>
          The dashboard changed after you started editing. Your changes are still here. If you replace theirs, the
          filters they added stay.
        </p>
        <div className={styles.choices}>
          <Button data-autofocus onClick={close}>
            Keep editing
          </Button>
          <Button
            pending={choosing}
            onClick={() => {
              void resolveConflict("theirs");
            }}
          >
            Discard mine and load theirs
          </Button>
          <Button
            pending={choosing}
            onClick={() => {
              void resolveConflict("mine");
            }}
          >
            Replace theirs with mine
          </Button>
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

const contentOf = (details: EditedDetails, cards: readonly EditedCard[]) =>
  JSON.stringify(toDashboardInput({ ...details, knownTags: undefined }, cards, 0));

const detailsOf = ({
  name,
  description,
  refresh_seconds,
  hide_events = false,
  tags,
  filters,
  tabs,
}: Dashboard): EditedDetails => ({
  name,
  description,
  refresh_seconds,
  hide_events,
  tags,
  knownTags: tags,
  filters,
  tabs: toEditedTabs(tabs),
  known: idsOf(filters),
});
