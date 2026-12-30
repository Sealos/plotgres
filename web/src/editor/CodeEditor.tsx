import { autocompletion, closeBrackets, closeBracketsKeymap } from "@codemirror/autocomplete";
import { defaultKeymap, history, historyKeymap, indentLess, indentMore } from "@codemirror/commands";
import { PostgreSQL } from "@codemirror/lang-sql";
import { bracketMatching, indentOnInput } from "@codemirror/language";
import { highlightSelectionMatches, search, searchKeymap } from "@codemirror/search";
import { Annotation, Compartment, EditorState, Prec } from "@codemirror/state";
import {
  drawSelection,
  dropCursor,
  EditorView,
  highlightActiveLineGutter,
  highlightSpecialChars,
  type KeyBinding,
  keymap,
  lineNumbers,
  placeholder,
} from "@codemirror/view";
import { useEffect, useId, useImperativeHandle, useLayoutEffect, useRef, useState } from "react";

import { cursorAfterFormat, type FormatResult, formatSql } from "../sql/format";
import {
  completionKeys,
  completionSources,
  parameterMarks,
  placeProblem,
  problemField,
  setProblem,
} from "./extensions";
import type { SqlEditorProps, SqlRun } from "./SqlEditor";
import { nameKeys } from "../ui";
import styles from "./SqlEditor.module.css";
import { theme } from "./theme";

/** Marks changes that come from the parent, which already knows about them. */
const fromParent = Annotation.define<true>();

const noParameters: readonly string[] = [];

const isMac = /Mac|iP(hone|ad|od)/.test(navigator.userAgent);

/** How to start, in an empty editor. Screens for fingers have no keys. */
const startHint = () =>
  window.matchMedia("(pointer: coarse)").matches
    ? "Write a query here, then select Run.\n{{name}} adds a parameter."
    : `Write a query here, or insert a table from the schema.\n${nameKeys("Mod+Enter")} runs it. {{name}} adds a parameter.`;

/** The selection, or undefined if it is empty or only space. */
function selectedRun(state: EditorState): SqlRun | undefined {
  const { from, to } = state.selection.main;
  const sql = state.sliceDoc(from, to);
  return sql.trim() === "" ? undefined : { sql, from };
}

const currentRun = ({ state }: EditorView): SqlRun => selectedRun(state) ?? { sql: state.doc.toString(), from: 0 };

async function formatView(view: EditorView): Promise<FormatResult> {
  const before = view.state.doc;
  const result = await formatSql(before.toString());
  if (!result.ok || view.state.doc !== before || view.state.readOnly || result.sql === before.toString()) {
    return result;
  }
  view.dispatch({
    changes: { from: 0, to: before.length, insert: result.sql },
    selection: { anchor: cursorAfterFormat(before.toString(), view.state.selection.main.head, result.sql) },
    scrollIntoView: true,
    userEvent: "input.format",
  });
  return result;
}

/** The keys of the product. `current` returns the latest props. */
const productKeys = (current: () => SqlEditorProps): readonly KeyBinding[] => [
  {
    key: "Mod-Enter",
    run: (view) => {
      current().onRun?.(currentRun(view));
      return true;
    },
  },
  {
    key: "Mod-Shift-Enter",
    run: (view) => {
      current().onRun?.({ sql: view.state.doc.toString(), from: 0 });
      return true;
    },
  },
  {
    key: "Mod-.",
    run: () => {
      current().onCancel?.();
      return true;
    },
  },
  {
    key: "Mod-s",
    preventDefault: true,
    run: () => {
      current().onSave?.();
      return true;
    },
  },
];

/**
 * Shift, Alt and F. Not one of the keys above, because Option types another character
 * on a Mac, so that only the position of the key says which one it is.
 */
const formatKey = (current: () => SqlEditorProps) =>
  EditorView.domEventHandlers({
    keydown: (event, view) => {
      const isF = event.code === "KeyF" || event.key.toLowerCase() === "f";
      if (!isF || !event.shiftKey || !event.altKey || event.ctrlKey || event.metaKey) {
        return false;
      }
      void formatView(view).then((result) => {
        if (!result.ok) {
          current().onFormatFailed?.(result.message);
        }
      });
      return true;
    },
  });

/** Loaded by SqlEditor.tsx, which describes the props. */
export default function CodeEditor(props: SqlEditorProps) {
  const { ref, label, value, documentId, readOnly = false, problem } = props;
  const id = useId();
  const host = useRef<HTMLDivElement>(null);
  const [view, setView] = useState<EditorView>();
  const [settings] = useState(() => new Compartment());
  /** Holds the history, so that it can start again. */
  const [past] = useState(() => new Compartment());
  /** The message of the error that is marked in the text. */
  const [marked, setMarked] = useState<string>();
  const latest = useRef(props);
  /** The text that the parent was last told about, or gave. */
  const known = useRef(value);
  const knownDocument = useRef(documentId);

  useLayoutEffect(() => {
    latest.current = props;
  });

  useLayoutEffect(() => {
    if (host.current === null) {
      return;
    }
    const current = () => latest.current;
    const created = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: known.current,
        extensions: [
          Prec.high(keymap.of([...completionKeys, ...productKeys(current)])),
          formatKey(current),
          lineNumbers(),
          highlightActiveLineGutter(),
          highlightSpecialChars(),
          past.of(history()),
          drawSelection(),
          dropCursor(),
          EditorView.lineWrapping,
          indentOnInput(),
          bracketMatching(),
          closeBrackets(),
          highlightSelectionMatches({ minSelectionLength: 2 }),
          search({ top: true }),
          PostgreSQL.extension,
          autocompletion({
            override: completionSources(() => ({
              catalog: current().catalog,
              parameters: current().parameters ?? noParameters,
              loadValues: current().loadValues,
            })),
            icons: false,
            defaultKeymap: false,
            maxRenderedOptions: 60,
          }),
          parameterMarks,
          problemField,
          theme,
          settings.of([]),
          keymap.of([
            ...closeBracketsKeymap,
            ...searchKeymap,
            ...historyKeymap,
            {
              key: "Escape",
              // Reached only when no list or panel was closed. Any other key ends it.
              run: (target) => {
                target.setTabFocusMode(60_000);
                return false;
              },
            },
            ...defaultKeymap,
          ]),
          EditorView.updateListener.of((update) => {
            if (
              update.docChanged &&
              !update.transactions.some((transaction) => transaction.annotation(fromParent) === true)
            ) {
              known.current = update.state.doc.toString();
              current().onChange(known.current);
            }
            if (update.selectionSet || update.docChanged) {
              const selected = selectedRun(update.state) !== undefined;
              if (selected !== (selectedRun(update.startState) !== undefined)) {
                current().onSelectionChange?.(selected);
              }
            }
            const message = update.state.field(problemField)?.message;
            if (message !== update.startState.field(problemField)?.message) {
              setMarked(message);
            }
          }),
        ],
      }),
    });
    setView(created);
    return () => {
      created.destroy();
      setView(undefined);
    };
  }, [settings, past]);

  useLayoutEffect(() => {
    if (view === undefined) {
      return;
    }
    const replaced = value !== known.current;
    const isOther = knownDocument.current !== undefined && documentId !== knownDocument.current;
    known.current = value;
    knownDocument.current = documentId;
    if (replaced || isOther) {
      // Undoing must not bring back what was there before, such as the text of another question.
      view.dispatch({
        ...(replaced && { changes: { from: 0, to: view.state.doc.length, insert: value } }),
        effects: [past.reconfigure([]), setProblem.of(undefined)],
        annotations: fromParent.of(true),
      });
      view.dispatch({ effects: past.reconfigure(history()) });
    }
  }, [view, past, value, documentId]);

  const invalid = marked !== undefined;
  useLayoutEffect(() => {
    view?.dispatch({
      effects: settings.reconfigure([
        EditorState.readOnly.of(readOnly),
        readOnly ? [] : [keymap.of([{ key: "Tab", run: indentMore, shift: indentLess }]), placeholder(startHint())],
        EditorView.contentAttributes.of({
          "aria-label": label,
          "aria-describedby": `${id}-help`,
          "aria-readonly": String(readOnly),
          "aria-errormessage": `${id}-problem`,
          "aria-invalid": String(invalid),
          autocapitalize: "off",
          autocorrect: "off",
          spellcheck: "false",
        }),
      ]),
    });
  }, [view, settings, readOnly, label, id, invalid]);

  useEffect(() => {
    if (view === undefined) {
      return;
    }
    const placed = problem && placeProblem(view.state.doc.toString(), problem);
    view.dispatch({
      effects: [
        setProblem.of(placed),
        ...(placed === undefined ? [] : [EditorView.scrollIntoView(placed.from, { y: "nearest", yMargin: 40 })]),
      ],
    });
  }, [view, problem]);

  useImperativeHandle(
    ref,
    () => ({
      focus: () => view?.focus(),
      insert: (text) => {
        if (view === undefined || view.state.readOnly) {
          return;
        }
        const { from, to } = view.state.selection.main;
        const joins = /[\p{L}\p{N}_$"]$/u.test(view.state.sliceDoc(Math.max(0, from - 1), from));
        const insert = joins ? ` ${text}` : text;
        view.dispatch({
          changes: { from, to, insert },
          selection: { anchor: from + view.state.toText(insert).length },
          scrollIntoView: true,
          userEvent: "input",
        });
        view.focus();
      },
      replace: (text) => {
        if (view === undefined || view.state.readOnly) {
          return;
        }
        view.dispatch({
          changes: { from: 0, to: view.state.doc.length, insert: text },
          selection: { anchor: view.state.toText(text).length },
          userEvent: "input",
        });
        view.focus();
      },
      format: async () => (view === undefined ? { ok: true, sql: known.current } : formatView(view)),
      current: () => (view === undefined ? { sql: known.current, from: 0 } : currentRun(view)),
      goToProblem: () => {
        const placed = view?.state.field(problemField);
        if (placed !== undefined) {
          view?.dispatch({ selection: { anchor: placed.from }, scrollIntoView: true });
        }
        view?.focus();
      },
    }),
    [view],
  );

  return (
    <>
      <div ref={host} className={styles.editor} />
      <p id={`${id}-help`} hidden>
        {readOnly
          ? "Read only."
          : `${isMac ? "Command" : "Control"} and Enter runs the query. To leave the editor with the keyboard, press Escape and then Tab.`}
      </p>
      <p id={`${id}-problem`} role="alert" className="visually-hidden">
        {marked}
      </p>
    </>
  );
}
