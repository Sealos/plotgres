import { useSession } from "../session/session";
import { Button, LoadingState, Select } from "../ui";
import styles from "./FolderField.module.css";
import { lastFolder, placeOptions } from "./folders";
import type { useFolders } from "./library";

interface FolderFieldProps {
  /** Those of the form, which cannot be saved until they are loaded. */
  places: ReturnType<typeof useFolders>;
  /** Without it, the folder that this person chose last. */
  defaultValue?: string | undefined;
  /** For a form that follows the choice. An empty value is none. */
  value?: string;
  onChange?: (folder: string) => void;
  /** What the folder decides, if it is not what it decides for questions and dashboards. */
  hint?: string;
  /** A folder that cannot be chosen. */
  without?: string;
}

/**
 * Where to put something. There is no field until the folders are loaded, because a form must not
 * save with another folder than the person sees: until then `places.isLoaded` disables its button.
 */
export function FolderField({
  places: { folders, isLoaded, error, reload },
  defaultValue,
  value,
  onChange,
  without,
  hint = "Everyone can see what is in team folders. To see the data, they also need access to its connection.",
}: FolderFieldProps) {
  const { user } = useSession();
  if (!isLoaded) {
    return error === undefined ? (
      <LoadingState>Loading the folders</LoadingState>
    ) : (
      <div role="alert" className={styles.failure}>
        <p>The folders could not be loaded, so nothing can be saved yet. {error.message}</p>
        <Button onClick={reload}>Try again</Button>
      </div>
    );
  }
  return (
    <Select
      name="folder"
      label="Folder"
      {...(value === undefined ? { defaultValue: defaultValue ?? lastFolder(user.id, folders) } : { value })}
      onChange={({ target }) => {
        onChange?.(target.value);
      }}
      options={[
        ...(value === "" ? [{ value: "", label: "Choose a folder" }] : []),
        ...placeOptions(folders).filter((option) => option.value !== without),
      ]}
      hint={hint}
    />
  );
}
