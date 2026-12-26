import { Tooltip } from "../ui";
import styles from "./FigureNote.module.css";

/** As in Tooltip.module.css: other browsers show none. */
const hasTooltips = typeof CSS === "undefined" || CSS.supports("position-area", "bottom");

interface FigureNoteProps {
  /** The whole sentence, and shorter forms of it for less room. */
  texts: readonly string[];
  /** Which of them has room, see fitNote. */
  form: number;
  isWarning: boolean;
}

/**
 * Says with a large number which one it is. A warning stands out, because people take a number for the latest and for the only one. A shorter
 * form shows the whole sentence when somebody points at it, presses it or goes to it with the keyboard.
 */
export function FigureNote({ texts: [whole = "", ...shorter], form, isWarning }: FigureNoteProps) {
  const short = shorter[form - 1];
  return (
    <p className={styles.note} data-warning={isWarning || undefined}>
      {short === undefined ? whole : <Tooltip text={whole} onPress>{(props) => <button {...props} type="button" title={hasTooltips ? undefined : whole} className={styles.short}>{short}</button>}</Tooltip>}
    </p>
  );
}
