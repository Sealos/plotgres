import { Checkbox, Dialog, nameKeys, useWide } from "../ui";
import kbd from "../ui/Kbd.module.css";
import styles from "./ShortcutsDialog.module.css";
import { setSingleKeys, shortcuts, useSingleKeys } from "./shortcuts";

/** Everything that the keyboard can do. */
export function ShortcutsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const isOn = useSingleKeys();
  const wide = useWide();
  return (
    <Dialog open={open} wide title="Keyboard" loses={false} onClose={onClose}>
      <div className={styles.groups}>
        {shortcuts
          .filter(({ onlyWide }) => wide || onlyWide !== true)
          .map(({ title, keys }) => (
            <section key={title} className={styles.group}>
              <h3>{title}</h3>
              <dl>
                {keys.map(([key, does]) => (
                  <div key={key}>
                    <dt>
                      <kbd className={kbd.keys}>{nameKeys(key)}</kbd>
                    </dt>
                    <dd>{does}</dd>
                  </div>
                ))}
              </dl>
            </section>
          ))}
      </div>
      <Checkbox
        name="single-keys"
        label="Keys that work alone"
        hint="Shortcuts such as C or W, without another key. Turn them off if you use voice control. This browser remembers your choice."
        checked={isOn}
        onChange={(event) => {
          setSingleKeys(event.target.checked);
        }}
      />
    </Dialog>
  );
}
