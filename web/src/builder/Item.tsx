import { type ReactNode, useEffect, useId, useRef } from "react";

import { Button, cx, Icon, IconButton } from "../ui";
import styles from "./BuilderPanel.module.css";
import { noticesAt } from "./choices";
import { type SectionName, useBuilding } from "./context";
import { Picker, type PickerGroup } from "./Picker";

interface ItemProps {
  section: SectionName;
  /** Such as filters[2]. */
  part: string;
  text: ReactNode;
  /** The same without markup, for the buttons. */
  name: string;
  /** Below the text, such as what a join does to the rows. */
  note?: ReactNode;
  /** It still needs something from the person, which is not a mistake yet. */
  waitsFor?: string | undefined;
  /** Below its warnings, a button that corrects them. */
  remedy?: ReactNode;
  onRemove: () => void;
  /** Moves it among the others. Absent where the order does not matter or cannot change. */
  onMove?: { up: (() => void) | undefined; down: (() => void) | undefined } | undefined;
  /** The settings. */
  children?: ReactNode;
}

/** One part of the question on a line. Pressing it opens its settings below. */
export function Item({ section, part, text, name, note, waitsFor, remedy, onRemove, onMove, children }: ItemProps) {
  const { open, setOpen, wantsFocus, focusSection, problems, warnings } = useBuilding();
  const id = useId();
  const settings = useRef<HTMLDivElement>(null);
  const isOpen = open === part && children !== undefined;
  const takesFocus = isOpen ? wantsFocus : false;
  useEffect(() => {
    if (takesFocus !== false) {
      const all = settings.current;
      const move = takesFocus === true ? undefined : all?.querySelector<HTMLElement>(`[data-move=${takesFocus}]`);
      (
        move ??
        all?.querySelector<HTMLElement>("[data-autofocus]") ??
        all?.querySelector<HTMLElement>("input, select, button")
      )?.focus();
    }
  }, [takesFocus, part]);
  const wrong = waitsFor === undefined ? [...new Set(noticesAt(problems, part).map(({ message }) => message))] : [];
  const doubtful = noticesAt(warnings, part);
  return (
    <li
      className={cx(
        styles.item,
        isOpen && styles.openItem,
        waitsFor !== undefined && styles.waiting,
        wrong.length > 0 && styles.wrong,
      )}
    >
      <div className={styles.line}>
        {children === undefined ? (
          <span className={styles.text}>{text}</span>
        ) : (
          <button
            type="button"
            className={styles.text}
            aria-expanded={isOpen}
            aria-controls={isOpen ? `${id}-settings` : undefined}
            aria-describedby={wrong.length + doubtful.length > 0 ? `${id}-notices` : undefined}
            onClick={() => {
              setOpen(isOpen ? undefined : part);
            }}
          >
            {text}
            <Icon name={isOpen ? "chevron-down" : "chevron-right"} size={12} />
          </button>
        )}
        <IconButton
          icon="close"
          label={`Remove ${name}`}
          onClick={() => {
            setOpen(undefined);
            onRemove();
            focusSection(section);
          }}
        />
      </div>
      {note !== undefined && <p className={styles.note}>{note}</p>}
      {waitsFor !== undefined && <p className={styles.waits}>{waitsFor}</p>}
      <div id={`${id}-notices`}>
        {wrong.map((message) => (
          <p key={message} className={styles.problem}>
            <Icon name="error" size={14} />
            {message}
          </p>
        ))}
        {doubtful.map(({ message }) => (
          <p key={message} className={styles.warning}>
            <Icon name="warning" size={14} />
            {message}
          </p>
        ))}
      </div>
      {remedy !== undefined && remedy !== false && <div className={styles.remedy}>{remedy}</div>}
      {isOpen && (
        <div
          ref={settings}
          id={`${id}-settings`}
          role="group"
          aria-label={`Settings of ${name}`}
          className={styles.settings}
        >
          {children}
          {onMove !== undefined && (onMove.up ?? onMove.down) !== undefined && (
            <div className={styles.moves}>
              <Button variant="quiet" data-move="up" aria-disabled={onMove.up === undefined} onClick={onMove.up}>
                Move up
              </Button>
              <Button variant="quiet" data-move="down" aria-disabled={onMove.down === undefined} onClick={onMove.down}>
                Move down
              </Button>
            </div>
          )}
        </div>
      )}
    </li>
  );
}

interface SectionProps {
  section: SectionName;
  title: string;
  /** Such as "Add a filter". */
  add: string;
  groups: readonly PickerGroup[];
  /** Said in the list if there is nothing to add. */
  empty: string;
  onAdd: (key: string) => void;
  selected?: ReadonlySet<string>;
  children?: ReactNode;
}

/** A heading with a button that adds to what is below it. */
export function Section({ section, title, add, groups, empty, onAdd, selected, children }: SectionProps) {
  const { sectionId, choices } = useBuilding();
  const id = sectionId(section);
  return (
    <section aria-labelledby={`${id}-title`} className={styles.section}>
      <header>
        <h2 id={`${id}-title`}>{title}</h2>
        <Picker
          label={add}
          // What is possible with a column is known only from the server.
          groups={choices === undefined ? [] : groups}
          empty={choices === undefined ? "What can be added is not known yet." : empty}
          onChoose={onAdd}
          selected={selected}
          trigger={(props) => (
            <Button {...props} id={id} variant="quiet" icon="plus">
              {add}
            </Button>
          )}
        />
      </header>
      {children}
    </section>
  );
}
