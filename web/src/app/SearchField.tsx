import { Icon, Kbd } from "../ui";
import styles from "./SearchField.module.css";

interface SearchFieldProps {
  label: string;
  value: string;
  onChange: (value: string) => void;
  autoFocus?: boolean;
}

/** Narrows a list on the page while typing. */
export function SearchField({ label, value, onChange, autoFocus = false }: SearchFieldProps) {
  return (
    <label className={styles.search}>
      <Icon name="search" />
      <span className="visually-hidden">{label}</span>
      <input
        type="search"
        placeholder={label}
        autoComplete="off"
        spellCheck={false}
        data-search
        data-autofocus={autoFocus || undefined}
        value={value}
        onChange={(event) => { onChange(event.target.value); }}
      />
      <Kbd keys="/" />
    </label>
  );
}
