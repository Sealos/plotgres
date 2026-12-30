import { useCallback, useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router";

import { describeError, toApiError } from "../api/failures";
import { alertsPath } from "../alerts/AlertsDialog";
import type { QuestionAlerts } from "../alerts/types";
import type { ConnectionSummary, Named, Question, QuestionSchedule, QuestionUsage } from "../api/types";
import { useResource } from "../api/useResource";
import { noteFolder, personalFolder } from "../app/folders";
import { noteLostTags, withoutSameTags } from "../app/TagsField";
import { settle, useLatest, usePageNavigate } from "../app/late";
import { useLibrary, withoutQuestion } from "../app/library";
import { newQuestionNames } from "../connections/access";
import { useManagedPlace } from "../files/FromFiles";
import { schedulePath } from "../schedules/ScheduleDialog";
import { dropDraft, hasNewerDraft, readDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { useKeepDraft } from "../session/useKeepDraft";
import { useToast } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { withoutBrokenLinks } from "./tableColumns";
import { type Draft, isChanged, isNewDraft, parseDraft, redefine, toQuestionInput } from "./draft";

export interface QuestionEditorProps {
  /** Those on which this person may make such a question. */
  connections: readonly ConnectionSummary[];
  /** The saved question. Absent for a new one. */
  question?: Question;
  /** Where a new question starts. */
  connectionId?: string | undefined;
  /** The unsaved work that a new question continues, by the name of its draft. */
  continues?: string | undefined;
  /** Called when a new question got its address, before going there. */
  onCreated: (question: Question) => void;
}

const nowhere: readonly Named[] = [];

export type QuestionDialogName = "save" | "copy" | "history" | "delete" | "schedule" | "alerts" | "versions";

/** Applies what was saved in the dialog. A chart that somebody changed meanwhile is also how they want to see it. */
function settleDraft<D extends Draft>(current: D, sent: D, stored: D): D {
  const { name, description, tags, showAs } = stored;
  // Its columns can have other names by now.
  const { chart, columns } =
    stored.kind === "builder" && current.kind === "builder" && current.definition
      ? redefine(stored, current.definition)
      : stored;
  return settle(current, sent, {
    name,
    description,
    tags,
    ...(current.columns === sent.columns ? { columns } : {}),
    ...(current.chart === sent.chart ? { showAs, chart } : {}),
  } as Partial<D>);
}

/** What changes do to a question need, in the words of its kind. */
const words = {
  sql: { it: "this SQL", make: "write SQL" },
  builder: { it: "this question", make: "build questions" },
} as const;

/**
 * A question while a person changes it: what is saved, what is not, and saving it. It is the
 * same for every kind. QuestionDialogs shows the dialogs that belong to it.
 */
export function useQuestionDraft<D extends Draft>(
  { connections, question, connectionId, continues, onCreated }: QuestionEditorProps,
  /** Of the kind of the question. */
  empty: D,
  read: (question: Question) => D,
) {
  const { api, user } = useSession();
  const navigate = usePageNavigate();
  const toast = useToast();
  const library = useLibrary();
  const { kind } = empty;
  const newName = continues ?? newQuestionNames[kind];
  const [saved, setSaved] = useState(question);
  const [restored] = useState(() => {
    const kept = parseDraft(readDraft(user.id, question?.id ?? newName));
    return kept?.kind === kind ? (kept as D) : undefined;
  });
  const [draft, setDraft] = useState<D>(() => {
    // From now on it is unsaved work like any other.
    const start = restored && { ...restored, isJustMade: undefined };
    if (question !== undefined) {
      return start ?? read(question);
    }
    const known = connections.find(({ id }) => id === connectionId)?.id;
    // Not another one in place of that for which it was written.
    const written = restored?.connectionId === "" ? undefined : restored?.connectionId;
    const chosen = known ?? written ?? connections[0]?.id ?? "";
    return {
      ...(start ?? empty),
      connectionId: chosen,
      ...(kind === "builder" && written !== undefined && chosen !== written ? { isMoved: true } : {}),
    };
  });
  const change = useCallback((changes: Partial<D>) => {
    setDraft((current) => ({ ...current, ...changes }));
  }, []);
  const [, setSearch] = useSearchParams();
  const changeConnection = (id: string) => {
    setDraft((current) => ({ ...current, connectionId: id, isMoved: undefined }));
    if (saved === undefined) {
      // Otherwise a reload would go back to the connection in the address.
      setSearch(
        (search) => {
          search.set("connection", id);
          return search;
        },
        { replace: true },
      );
    }
  };
  const [dialog, setDialog] = useState<QuestionDialogName>();
  /** What could not be saved, because someone else saved a newer version. */
  const [conflict, setConflict] = useState<D>();
  const [saving, setSaving] = useState(false);
  const writing = useLatest();
  /** Undefined if it was deleted, or this person may not make such a question on it any more. */
  const connection = connections.find(({ id }) => id === draft.connectionId);

  const title = draft.name === "" ? "New question" : draft.name;
  usePageTitle(title);

  const changed = useMemo(() => isChanged(draft, saved), [draft, saved]);
  const schedule = useResource<QuestionSchedule>(saved?.scheduled === true ? schedulePath(saved.id) : undefined);
  const alerts = useResource<QuestionAlerts>(saved === undefined ? undefined : alertsPath(saved.id));
  /** Asked for once somebody changes something, because only then it matters. */
  const managed = useManagedPlace("question", saved?.id);
  const usage = useResource<QuestionUsage>(
    saved !== undefined && changed ? `/api/questions/${saved.id}/usage` : undefined,
  );
  const draftName = saved?.id ?? newName;
  useKeepDraft(draftName, changed ? draft : undefined);
  const [welcome] = useState(() => {
    if (restored === undefined || restored.isJustMade === true) {
      return undefined;
    }
    const back = "Your unsaved changes are back.";
    if (connection === undefined) {
      return `${back} Their connection was deleted, or you may not ${words[kind].make} on it any more, so choose another one.`;
    }
    return draft.isMoved === true
      ? `${back} They were made on another connection, so nothing runs until you press Run.`
      : back;
  });
  useEffect(() => {
    if (welcome !== undefined) {
      toast("success", welcome);
    }
  }, [welcome, toast]);

  /** Calls `action` if the connection can be used. */
  const onConnection = (action: () => void) => {
    if (connection === undefined) {
      const { it, make } = words[kind];
      toast(
        "error",
        `The connection of ${it} was deleted, or you may not ${make} on it any more. Choose another connection first.`,
      );
    } else {
      action();
    }
  };

  /** Writes the draft, as a new question or over the saved one. Throws what the server answers. */
  async function write(next: D, id: string | undefined) {
    const signal = writing.begin();
    setSaving(true);
    const body =
      id === undefined
        ? toQuestionInput({ ...next, columns: withoutBrokenLinks(next.columns) }, saved?.visualization)
        : withoutSameTags(toQuestionInput({ ...next, folderId: undefined }, saved?.visualization), saved?.tags);
    let stored: Question;
    try {
      stored = await api.request<Question>(id === undefined ? "/api/questions" : `/api/questions/${id}`, {
        method: id === undefined ? "POST" : "PUT",
        body,
      });
    } finally {
      setSaving(false);
    }
    // Its name and its kind of chart are also in the lists.
    library?.questions.reload();
    if (id === undefined && next.folderId !== undefined) {
      noteFolder(user.id, next.folderId);
    }
    toast("success", `${stored.name} was saved.${noteLostTags(body.tags, stored.tags)}`);
    if (signal.aborted) {
      // The person left. What they wrote after this was sent is still unsaved.
      dropDraft(user.id, draftName, draft);
      return;
    }
    setSaved(stored);
    // What was changed meanwhile stays, as a change of the new version.
    setDraft((current) => ({
      ...settleDraft(current, draft, {
        ...next,
        name: stored.name,
        description: stored.description,
        tags: stored.tags,
      }),
      version: stored.version,
      knownTags: stored.tags,
    }));
    setConflict(undefined);
    if (id === undefined) {
      writeDraft(user.id, draftName, undefined);
      if (saved === undefined) {
        onCreated(stored);
      }
      await navigate(`/questions/${stored.id}`, { replace: saved === undefined });
    }
  }

  /** Saves over the known version. Returns whether the dialog with the name is done. */
  async function saveOver(next: D, id: string) {
    try {
      await write(next, id);
      return true;
    } catch (error) {
      const { code, status } = toApiError(error);
      if (code === "version_conflict") {
        // Also what was just written in the dialog, for people who go on editing.
        setDraft((current) => settleDraft(current, draft, next));
        setConflict(next);
        return true;
      }
      const advice = status === 404 ? ' "Save as a new question" keeps your work.' : "";
      toast("error", `The question was not saved. ${describeError(error)}${advice}`);
      return false;
    }
  }

  function save() {
    if (saved === undefined) {
      setDialog("save");
    } else if (changed) {
      void saveOver(draft, saved.id);
    } else {
      toast("success", "There is nothing new to save.");
    }
  }

  return {
    connections,
    /** Whether a copy would show others what only this person can see. Nobody knows it of a question that is gone. */
    mayBePrivate:
      saved === undefined ? continues !== undefined && !isNewDraft(continues) : saved.folder_id === personalFolder,
    connection,
    saved,
    draft,
    setDraft,
    change,
    changeConnection,
    changed,
    /** Loaded only if the saved question has one. */
    schedule: saved?.scheduled === true ? schedule.data : undefined,
    /** Those that the person sees, on the saved question. */
    alerts: alerts.data?.alerts ?? [],
    reloadAlerts: alerts.reload,
    /** The dashboards that will show what is not saved yet. */
    /** From which files it comes, or undefined. */
    managed,
    usedOn: usage.data?.dashboards ?? nowhere,
    readBy: usage.data?.questions ?? nowhere,
    /** After the question was moved or got another owner, which is no change of what it asks. */
    refile: () => {
      if (saved !== undefined) {
        api
          .request<Question>(`/api/questions/${saved.id}`)
          .then(({ folder_id, owner }) => {
            setSaved((current) => current && { ...current, folder_id, owner });
          })
          .catch(() => undefined); // Then the next save says what is wrong.
      }
    },
    /** Its name and its kind of chart are also in the lists. */
    reloadLists: () => {
      library?.questions.reload();
    },
    changeSchedule: (next: QuestionSchedule) => {
      setSaved((current) => current && { ...current, scheduled: next.schedule !== null });
      schedule.replace(next);
    },
    draftName,
    /** Whether it started with unsaved work of this browser. */
    wasRestored: restored !== undefined,
    title,
    onConnection,
    dialog,
    setDialog,
    conflict,
    setConflict,
    saving,
    write,
    saveOver,
    save: () => {
      onConnection(save);
    },
    /** Gives up what is not saved. */
    discard: () => {
      setDraft((current) => (saved === undefined ? { ...empty, connectionId: current.connectionId } : read(saved)));
    },
    /** Shows a version without what this person changed. */
    load: (newest: Question) => {
      setConflict(undefined);
      setSaved(newest);
      setDraft(read(newest));
    },
    /**
     * After the question was deleted. The draft is that of the moment when the person confirmed. It stays, for when
     * the question comes back from the archive.
     */
    leaveDeleted: () => {
      if (saved !== undefined) {
        withoutQuestion(library?.questions, saved.id);
      }
      if (!hasNewerDraft(user.id, draftName, draft)) {
        void navigate("/questions", { replace: true });
      } else {
        toast("success", 'What you wrote in the meantime is still here. "Save as a new question" keeps it.');
      }
    },
  };
}

export type QuestionDraft<D extends Draft> = ReturnType<typeof useQuestionDraft<D>>;
