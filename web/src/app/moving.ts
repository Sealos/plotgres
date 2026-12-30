import { pageAddress, pagesBegin } from "../address";
import { describeError } from "../api/failures";
import type { Named } from "../api/types";
import { useSession } from "../session/session";
import { describeLost, eventsOnDashboards, lostIn } from "./lost";
import { useToast } from "../ui";
import { nameOfFolder, personalFolder } from "./folders";
import { useLibrary, type LibraryItem, isQuestion } from "./library";

/** Names an item in a request. */
export interface ItemReference {
  kind: "question" | "dashboard";
  id: string;
}

export interface NamedReference extends ItemReference {
  name: string;
}

/** Something that was chosen in a list. */
export interface Chosen extends NamedReference {
  owner: Named;
  /** Where it is. Absent in a list of what is private to others. */
  folder_id?: string;
  /** Whether this person marked it, if that is known. */
  favourite?: boolean;
}

export const chosenFrom = (item: LibraryItem): Chosen => ({
  kind: isQuestion(item) ? "question" : "dashboard",
  id: item.id,
  name: item.name,
  owner: item.owner,
  folder_id: item.folder_id,
  favourite: item.favourite === true,
});

/** For a request, which accepts nothing else. */
export const referTo = ({ kind, id }: ItemReference): ItemReference => ({ kind, id });

export const countOf = (count: number) => (count === 1 ? "1 item" : `${String(count)} items`);

/** What the items are, such as "question", "dashboards" or, for both kinds together, "items". */
export function kindOf(items: readonly ItemReference[]): string {
  const [first, ...others] = new Set(items.map(({ kind }) => kind));
  const kind = first === undefined || others.length > 0 ? "item" : first;
  return items.length === 1 ? kind : `${kind}s`;
}

/** The name of one item, or how many there are. */
export const nameOf = (items: readonly NamedReference[]) =>
  items.length === 1 ? (items[0]?.name ?? "") : `${String(items.length)} ${kindOf(items)}`;

/** What a drag from the library has: whole addresses, because it can end in the window of another Plotgres. Links have one of their own. */
const dragType = "application/x-plotgres-items";

export function startDrag(data: DataTransfer, items: readonly ItemReference[]) {
  data.setData(dragType, items.map(({ kind, id }) => location.origin + pageAddress(`/${kind}s/${id}`)).join(" "));
  data.effectAllowed = "move";
}

/** Whether something can be dropped. What it is stays hidden until then. */
export const mayDrop = ({ types }: DataTransfer) => types.includes(dragType) || types.includes("text/uri-list");

/** The questions and dashboards of a drag, which can also be links to them. */
export function droppedItems(data: DataTransfer): readonly ItemReference[] {
  const text = data.getData(dragType) || data.getData("text/uri-list");
  const items = text.split(/\s+/).flatMap((entry) => {
    const here = location.origin + pagesBegin;
    const [, kind, id] =
      /^(question|dashboard)s\/([0-9a-f-]{36})(?:$|[/?#])/.exec(
        entry.startsWith(here) ? entry.slice(here.length) : "",
      ) ?? [];
    return kind === undefined || id === undefined ? [] : [{ kind: kind as ItemReference["kind"], id }];
  });
  return items;
}

/** Loads again what the shell knows about the library. */
export function useReloadLibrary() {
  const library = useLibrary();
  return () => {
    library?.dashboards.reload();
    library?.questions.reload();
    library?.folders.reload();
  };
}

/** Puts items into a folder. Rejects with the answer of the server. */
export function useMove() {
  const { api } = useSession();
  const library = useLibrary();
  const reload = useReloadLibrary();
  const toast = useToast();
  return async (items: readonly ItemReference[], folderId: string, withQuestions = false) => {
    const folders = library?.folders.data?.folders ?? [];
    // Asked before, because the choice of the events ends with the move.
    const lost = describeLost(lostIn(folders, await eventsOnDashboards(api, items), folderId));
    await api.request("/api/library/move", {
      method: "POST",
      body: { items: items.map(referTo), folder_id: folderId, ...(withQuestions ? { with_questions: true } : {}) },
    });
    const folder = nameOfFolder(folders, folderId);
    const where = folderId === personalFolder ? "your personal folder" : folder;
    toast(
      "success",
      `${items.length === 1 ? "It is" : `${countOf(items.length)} are`} in ${where} now.${lost === "" ? "" : ` ${lost}`}`,
    );
    reload();
  };
}

/** The same for what was dropped on a folder, which has no other place to say why it failed. */
export function useDrop() {
  const move = useMove();
  const toast = useToast();
  return (folderId: string, items: readonly ItemReference[]) => {
    if (items.length > 0) {
      move(items, folderId).catch((error: unknown) => {
        toast("error", `Nothing was moved. ${describeError(error)}`);
      });
    }
  };
}
