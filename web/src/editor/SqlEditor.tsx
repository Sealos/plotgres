import { lazy, type Ref, Suspense } from "react";

import type { Catalog } from "../sql/catalog";
import type { FormatResult } from "../sql/format";
import { ErrorBoundary } from "../ui";
import styles from "./SqlEditor.module.css";

const CodeEditor = lazy(() => import("./CodeEditor"));

/** SQL to run, and where it starts in the editor, which places its errors. */
export interface SqlRun {
  sql: string;
  /** In UTF-16 units, 0 unless only a selection runs. */
  from: number;
}

export interface SqlProblem {
  message: string;
  /**
   * The character it is about, counted from 1 as PostgreSQL does, in the SQL that ran.
   * The server translates it back if it replaced parameters. Absent if unknown.
   */
  position?: number;
  /** The `from` of the run. */
  from?: number;
  /** The SQL that ran. If the text is another one by now, the error has no place in it. */
  sql?: string | undefined;
}

export interface SqlEditorHandle {
  focus: () => void;
  /** Puts text in place of the selection and moves the focus to the editor. */
  insert: (text: string) => void;
  /** Puts another text in place of all, which can be undone. */
  replace: (text: string) => void;
  /** Lays out the text, unless it is not valid. */
  format: () => Promise<FormatResult>;
  /** The selection, or everything if nothing is selected. */
  current: () => SqlRun;
  /** Moves the cursor to the marked error. */
  goToProblem: () => void;
}

/** Asks for the values of a column that has only a few, or none. It never fails. */
export type LoadValues = (column: { schema: string; table: string; column: string }) => Promise<readonly string[]>;

export interface SqlEditorProps {
  ref?: Ref<SqlEditorHandle>;
  /** Names the editor for screen readers. */
  label: string;
  /** A text that did not come from `onChange` replaces the document, and the history starts again. */
  value: string;
  onChange: (value: string) => void;
  /**
   * Which document this is, such as the id of a question. Another one starts a new
   * history even if its text is the same. A new document can get its id later.
   */
  documentId?: string | undefined;
  readOnly?: boolean;
  /** Completes names and joins. Without it only keywords and functions are suggested. */
  catalog?: Catalog | undefined;
  /** Suggests values where the schema does not say which a column can have. */
  loadValues?: LoadValues | undefined;
  /** Names that are suggested between {{ and }}. */
  parameters?: readonly string[];
  /** Marked in the text until that part of it changes. Pass a new object for each attempt. */
  problem?: SqlProblem | undefined;
  /** Ctrl or Cmd with Enter runs the selection, or everything without one. With Shift, always everything. */
  onRun?: (run: SqlRun) => void;
  /** Ctrl or Cmd with a point. */
  onCancel?: () => void;
  /** Ctrl or Cmd with S. */
  onSave?: () => void;
  /** Called when Shift, Alt and F could not lay out the text. */
  onFormatFailed?: (message: string) => void;
  onSelectionChange?: (hasSelection: boolean) => void;
}

/**
 * A PostgreSQL editor that fills its container. The code behind it loads when it is
 * first shown, and until then the text can be read.
 *
 * Tab indents, so people who use only the keyboard leave with Escape and then Tab.
 * The description of the editor says so. Read-only editors do not use Tab.
 */
export function SqlEditor(props: SqlEditorProps) {
  return (
    <ErrorBoundary title="The editor cannot be shown">
      <Suspense
        fallback={
          <pre className={styles.loading} aria-busy="true" aria-label={props.label}>
            {props.value}
          </pre>
        }
      >
        <CodeEditor {...props} />
      </Suspense>
    </ErrorBoundary>
  );
}
