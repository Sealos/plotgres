import { useState } from "react";
import { Link } from "react-router";

import { describeError, toFormErrors } from "../api/failures";
import { toApiError } from "../api/failures";
import type { Folder } from "../api/types";
import { ArchiveNote } from "../app/ArchiveNote";
import { deepest, folderOptions, isWithin, nameOfFolder, pathTo, topFolder } from "../app/folders";
import { useFolders } from "../app/library";
import { useKnownTags } from "../app/pages";
import { useReloadLibrary } from "../app/moving";
import { LostWithFolder } from "../app/lost";
import { useSession } from "../session/session";
import {
  Button,
  ConfirmDialog,
  Dialog,
  Form,
  type FormErrors,
  requireFields,
  Select,
  TextField,
  textOf,
  useToast,
} from "../ui";
import styles from "./FolderDialogs.module.css";

export type FolderAction = "create" | "rename" | "move" | "delete" | "tags";

interface FolderDialogsProps {
  action: FolderAction;
  /** The one that is open. A new one goes into it. */
  folder: Folder;
  open: boolean;
  onClose: () => void;
  /** Called with the folder to show next. */
  onLeave: (id: string) => void;
}

const titles: Record<Exclude<FolderAction, "delete">, (name: string) => string> = {
  create: () => "New folder",
  rename: (name) => `Rename ${name}`,
  move: (name) => `Move ${name}`,
  tags: () => "Rename or merge a tag",
};

export function FolderDialogs({ action, folder, open, onClose, onLeave }: FolderDialogsProps) {
  return (
    <>
      <DeleteFolder folder={folder} open={open && action === "delete"} onClose={onClose} onLeave={onLeave} />
      <Dialog
        open={open && action !== "delete"}
        title={action === "delete" ? "" : titles[action](folder.name)}
        onClose={onClose}
      >
        {action === "tags" ? (
          <TagForm onClose={onClose} />
        ) : (
          <FolderForm action={action} folder={folder} onClose={onClose} />
        )}
      </Dialog>
    </>
  );
}

function FolderForm({ action, folder, onClose }: Omit<FolderDialogsProps, "onLeave" | "open">) {
  const { api } = useSession();
  const { folders } = useFolders();
  const reload = useReloadLibrary();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [parent, setParent] = useState(folder.parent_id ?? topFolder);
  // Those that could take it. The server knows how much is inside of it.
  const places = folders.filter(
    ({ id }) => pathTo(folders, id).length <= deepest && (action === "create" || !isWithin(folders, folder.id, id)),
  );

  async function submit(values: FormData) {
    const name = textOf(values, "name").trim();
    const parent = textOf(values, "folder");
    setPending(true);
    try {
      if (action === "create") {
        await api.request("/api/folders", { method: "POST", body: { name, parent_id: parent } });
      } else {
        await api.request(`/api/folders/${folder.id}`, {
          method: "PATCH",
          body: action === "rename" ? { name } : { parent_id: parent },
        });
      }
      reload();
      onClose();
    } catch (error) {
      const field = action === "move" ? "folder" : "name";
      setErrors(
        toFormErrors(error, {
          invalid_name: "name",
          folder_name_taken: field,
          folder_too_deep: "folder",
          unknown_folder: "folder",
          folder_in_itself: "folder",
        }),
      );
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) =>
        action === "move" ? {} : requireFields(values, { name: "Give the folder a name, for example Sales." })
      }
      onSubmit={(values) => {
        void submit(values);
      }}
    >
      {action !== "move" && (
        <TextField
          name="name"
          label="Name"
          autoComplete="off"
          defaultValue={action === "create" ? "" : folder.name}
          data-autofocus
        />
      )}
      {action !== "rename" && (
        <Select
          name="folder"
          label="Inside of"
          defaultValue={
            action === "create"
              ? places.some(({ id }) => id === folder.id)
                ? folder.id
                : topFolder
              : (folder.parent_id ?? topFolder)
          }
          options={folderOptions(places)}
          onChange={({ target }) => {
            setParent(target.value);
          }}
          hint={`Folders can be ${String(deepest)} levels deep.`}
        />
      )}
      {action === "move" && <LostWithFolder folder={folder} folders={folders} to={parent} />}
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          {action === "create" ? "Create folder" : action === "rename" ? "Rename" : "Move"}
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}

function DeleteFolder({ folder, open, onClose, onLeave }: Omit<FolderDialogsProps, "action">) {
  const { api } = useSession();
  const { folders } = useFolders();
  const reload = useReloadLibrary();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const [contents, setContents] = useState<"move" | "archive">("move");
  const parent = folder.parent_id ?? topFolder;
  /** The dialog stays, and the next folder must not get what was chosen for this one. */
  const close = () => {
    setError(undefined);
    setContents("move");
    onClose();
  };

  async function remove() {
    setPending(true);
    try {
      await api.request(`/api/folders/${folder.id}?contents=${contents}`, { method: "DELETE" });
      toast("success", `The folder ${folder.name} was deleted.`);
      setPending(false);
      onLeave(parent);
      close();
      reload();
    } catch (failure) {
      setError(describeError(failure));
      setPending(false);
    }
  }

  return (
    <ConfirmDialog
      open={open}
      danger
      title={`Delete the folder ${folder.name}?`}
      confirmLabel="Delete folder"
      pending={pending}
      error={error}
      onCancel={close}
      onConfirm={() => {
        void remove();
      }}
    >
      <fieldset className={styles.choice}>
        <legend>What happens to its contents?</legend>
        <label>
          <input
            type="radio"
            name="contents"
            checked={contents === "move"}
            onChange={() => {
              setContents("move");
            }}
          />
          <span>Move everything in it to {nameOfFolder(folders, parent)}</span>
        </label>
        <label>
          <input
            type="radio"
            name="contents"
            checked={contents === "archive"}
            onChange={() => {
              setContents("archive");
            }}
          />
          <span>Delete the folders in it too, and put all questions and dashboards into the archive</span>
        </label>
      </fieldset>
      {contents === "archive" && <ArchiveNote questions={2} dashboards={2} />}
      <p>
        The folder may contain questions that you cannot see or change. They move to {nameOfFolder(folders, parent)} in
        any case, and so do <Link to="/events">events</Link>.
        {parent === topFolder && " The events then appear on every chart."} Programs can no longer send events to this
        folder.
      </p>
    </ConfirmDialog>
  );
}

/** For administrators: a tag gets another name everywhere, or becomes one with another tag. */
function TagForm({ onClose }: { onClose: () => void }) {
  const { api } = useSession();
  const known = useKnownTags();
  const reload = useReloadLibrary();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  /** The name that another tag has, for which the person has to press again. */
  const [taken, setTaken] = useState<string>();

  async function submit(values: FormData) {
    const [from, to] = [textOf(values, "from"), textOf(values, "to").trim().toLowerCase()];
    setPending(true);
    try {
      await api.request("/api/tags/rename", { method: "POST", body: { from, to, merge: taken === to } });
      toast("success", taken === to ? `${from} is a part of ${to} now.` : `${from} is called ${to} now.`);
      reload();
      onClose();
    } catch (error) {
      setTaken(toApiError(error).code === "tag_exists" ? to : undefined);
      setErrors(toFormErrors(error, { tag_exists: "to", invalid_tags: "to", not_found: "from" }));
      setPending(false);
    }
  }

  if (known.length === 0) {
    return <p>Nothing has a tag yet.</p>;
  }
  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { to: "Enter the new name." })}
      onSubmit={(values) => {
        void submit(values);
      }}
    >
      <Select name="from" label="Tag" options={known.map((tag) => ({ value: tag, label: tag }))} />
      <TextField
        name="to"
        label="New name"
        autoComplete="off"
        suggestions={known}
        hint="With the name of another tag, the two become one."
        onChange={() => {
          setTaken(undefined);
        }}
      />
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          {taken === undefined ? "Rename" : "Merge the two tags"}
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}
