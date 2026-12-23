import { useSession } from "../session/session";
import { Select } from "../ui";
import { lastFolder, placeOptions } from "./folders";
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
      options={placeOptions(folders)}
      hint="Everybody sees what is in the folders of the team, but the data only with access to its connection."
    />
  );
}
