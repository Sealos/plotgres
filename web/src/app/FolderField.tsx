import { useSession } from "../session/session";
import { Select } from "../ui";
import { folderOptions, lastFolder } from "./folders";
import { useFolders } from "./library";

/** Where to put something new. It starts with the folder that this person chose last. */
export function FolderField({ defaultValue }: { defaultValue?: string | undefined }) {
  const { user } = useSession();
  const { folders } = useFolders();
  return (
    <Select
      // The folders can arrive later than the form.
      key={folders.length === 0 ? "loading" : "loaded"}
      name="folder"
      label="Folder"
      defaultValue={defaultValue ?? lastFolder(user.id, folders)}
      options={folderOptions(folders)}
      hint="Folders keep things in order. Who may see the data is decided by the connection."
    />
  );
}
