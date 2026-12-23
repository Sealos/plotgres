import {
  acceptCompletion,
  type Completion,
  type CompletionContext,
  type CompletionResult,
  completionKeymap,
  pickedCompletion,
  selectedCompletion,
} from "@codemirror/autocomplete";
import { type EditorState, StateEffect, StateField } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, type KeyBinding, WidgetType } from "@codemirror/view";

import type { Catalog } from "../sql/catalog";
import { suggest, type Suggestion } from "../sql/completion";
import { findParameters, malformedParameterMessage } from "../sql/parameters";
import type { SqlProblem } from "./SqlEditor";

const parameterMark = Decoration.mark({ class: "cm-parameter" });

function markParameters(state: EditorState): DecorationSet {
  const sql = state.doc.toString();
  const { uses, malformed } = findParameters(sql);
  return Decoration.set(
    [
      ...uses.map(({ from, to }) => parameterMark.range(from, to)),
      ...malformed.map((token) =>
        Decoration.mark({ class: "cm-malformed", attributes: { title: malformedParameterMessage(token) } }).range(
          token.from,
          // All that was meant to be the parameter, not only its braces.
          token.from + (/^\{\{[^{}\n]*\}\}/.exec(sql.slice(token.from))?.[0] ?? token.text).length,
        ),
      ),
    ],
    true,
  );
}

/** Marks {{name}} where it is a parameter, and other uses of {{ as mistakes. */
export const parameterMarks = StateField.define<DecorationSet>({
  create: markParameters,
  update: (marks, transaction) => (transaction.docChanged ? markParameters(transaction.state) : marks),
  provide: (field) => EditorView.decorations.from(field),
});

class ProblemMessage extends WidgetType {
  readonly #message: string;
  constructor(message: string) {
    super();
    this.#message = message;
  }
  override eq(other: ProblemMessage) {
    return other.#message === this.#message;
  }
  toDOM() {
    const element = document.createElement("div");
    element.className = "cm-problem-message";
    element.textContent = this.#message;
    // CodeEditor announces it. Inside of the text it would be read as a part of it.
    element.setAttribute("aria-hidden", "true");
    return element;
  }
}

interface PlacedProblem {
  from: number;
  to: number;
  message: string;
}

export const setProblem = StateEffect.define<PlacedProblem | undefined>();

/** The error of the last run. It moves with its text, and goes away once that is edited. */
export const problemField = StateField.define<PlacedProblem | undefined>({
  create: () => undefined,
  update(problem, transaction) {
    for (const effect of transaction.effects) {
      if (effect.is(setProblem)) {
        return effect.value;
      }
    }
    if (problem === undefined || !transaction.docChanged) {
      return problem;
    }
    return transaction.changes.touchesRange(problem.from, problem.to) !== false
      ? undefined
      : {
          ...problem,
          from: transaction.changes.mapPos(problem.from, 1),
          to: transaction.changes.mapPos(problem.to, -1),
        };
  },
  provide: (field) =>
    EditorView.decorations.compute([field, "doc"], (state) => {
      const problem = state.field(field);
      if (problem === undefined) {
        return Decoration.none;
      }
      const { from, to, message } = problem;
      return Decoration.set([
        ...(to > from ? [Decoration.mark({ class: "cm-problem" }).range(from, to)] : []),
        Decoration.widget({ widget: new ProblemMessage(message), block: true, side: 1 }).range(state.doc.lineAt(from).to),
      ]);
    }),
});

/** The word, name or sign at a character that is counted from 1, by code points as in PostgreSQL. */
export function placeProblem(text: string, { message, position, from = 0, sql }: SqlProblem): PlacedProblem | undefined {
  if (position === undefined || position < 1 || (sql !== undefined && !text.startsWith(sql, from))) {
    return undefined;
  }
  // A selection that ran can end inside of a word, and nothing behind it can be wrong.
  const ran = sql ?? text.slice(from);
  let start = 0;
  for (let left = position - 1; left > 0 && start < ran.length; left--) {
    start += (ran.codePointAt(start) ?? 0) > 0xffff ? 2 : 1;
  }
  const length = /^(?:"(?:[^"]|"")*"|'(?:[^']|'')*'|\{\{[^}\n]*\}\}|[\p{L}\p{N}_$]+|\S)/u.exec(ran.slice(start))?.[0].length ?? 0;
  const end = ran.trimEnd().length;
  if (length === 0 && end > 0 && start >= end) {
    // "At end of input": the last character is what can be seen.
    return { from: from + end - 1, to: from + end, message };
  }
  return { from: from + start, to: from + start + length, message };
}

function apply(suggestion: Suggestion) {
  return (view: EditorView, completion: Completion, from: number, to: number) => {
    const { label, prefix = "", suffix = "", call } = suggestion;
    const text = prefix + label + suffix;
    const parentheses = call !== undefined && view.state.sliceDoc(to, to + 1) !== "(" ? "()" : "";
    // A line break in a name can have another length in the text.
    const cursor = from + view.state.toText(text).length + (parentheses === "" ? 0 : call === "arguments" ? 1 : 2);
    view.dispatch({
      changes: { from, to, insert: text + parentheses },
      selection: { anchor: cursor },
      userEvent: "input.complete",
      annotations: pickedCompletion.of(completion),
    });
  };
}

/** What the list shows, with what it adds around the label. */
interface NameCompletion extends Completion {
  prefix?: string | undefined;
  suffix?: string | undefined;
}

const asCompletion = (suggestion: Suggestion, index: number): NameCompletion => ({
  prefix: suggestion.prefix,
  suffix: suggestion.suffix,
  // Equally good matches stay in their order, which for columns is that of the table.
  sortText: String(index).padStart(6, "0"),
  label: suggestion.label,
  type: suggestion.kind,
  apply: apply(suggestion),
  ...(suggestion.detail !== undefined && { detail: suggestion.detail }),
  // Text, never HTML: comments come from the database.
  ...(suggestion.info !== undefined && { info: suggestion.info }),
  ...(suggestion.boost !== undefined && { boost: suggestion.boost }),
});

/** Asks `suggest` once for each word, and lets the editor filter while it is typed. */
export function completionSource(current: () => { catalog: Catalog | undefined; parameters: readonly string[] }) {
  return ({ state, pos, explicit }: CompletionContext): CompletionResult | null => {
    const { catalog, parameters } = current();
    const found = suggest(state.doc.toString(), pos, catalog, parameters);
    if (found === undefined) {
      return null;
    }
    const typed = state.sliceDoc(found.from, pos);
    // Without being asked, only where a name is being written or must follow.
    if (!explicit && typed === "" && found.inString !== true && !/(?:\.|\{\{\s*|\b(?:from|join|on)\s)$/i.test(state.sliceDoc(Math.max(0, pos - 12), pos))) {
      return null;
    }
    return {
      from: found.from,
      to: found.to,
      options: found.items.map(asCompletion),
      // Quotes and one-letter aliases change what fits.
      ...(found.inString === true && { validFor: /^[^']*$/ }),
      ...(found.inString !== true && typed.length > 1 && !typed.startsWith('"') && { validFor: /^[\p{L}\p{N}_$]*$/u }),
    };
  };
}

/**
 * Enter starts a new line when accepting would change nothing. Missing parentheses do
 * not count, because a column can have the name of a function.
 */
const acceptUnlessTyped = (view: EditorView) => {
  const { label = "", prefix, suffix }: Partial<NameCompletion> = selectedCompletion(view.state) ?? {};
  const { head } = view.state.selection.main;
  const isTyped = view.state.sliceDoc(head - label.length, head) === label;
  const isInside = /[\p{L}\p{N}_$]/u.test(view.state.sliceDoc(head, head + 1));
  if (label !== "" && prefix === undefined && suffix === undefined && isTyped && !isInside) {
    return false;
  }
  return acceptCompletion(view);
};

export const completionKeys: readonly KeyBinding[] = [
  ...completionKeymap.map((binding) => (binding.key === "Enter" ? { ...binding, run: acceptUnlessTyped } : binding)),
  { key: "Tab", run: acceptCompletion },
];
