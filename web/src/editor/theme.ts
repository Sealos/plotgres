import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { EditorView } from "@codemirror/view";
import { tags } from "@lezer/highlight";

// The variables change with the theme by themselves, so there is one set of rules.
const highlighting = HighlightStyle.define([
  { tag: [tags.keyword, tags.bool, tags.null], color: "var(--syntax-keyword)" },
  { tag: tags.string, color: "var(--syntax-string)" },
  // Quoted names, which are not strings.
  { tag: tags.special(tags.string), color: "var(--color-text)" },
  { tag: tags.number, color: "var(--syntax-number)" },
  { tag: [tags.typeName, tags.standard(tags.name)], color: "var(--syntax-type)" },
  { tag: tags.comment, color: "var(--color-text-muted)", fontStyle: "italic" },
]);

const appearance = EditorView.theme({
  "&": {
    height: "100%",
    color: "var(--color-text)",
    backgroundColor: "var(--color-surface)",
    fontSize: "var(--text-label)",
  },
  "@media (pointer: coarse)": { "&": { fontSize: "var(--text-control)" } },
  "&.cm-focused": { outline: "none" },
  // Inside, because the pane around it cuts off what is outside.
  "&.cm-focused .cm-gutters": { boxShadow: "inset 2px 0 0 var(--color-accent-line)" },
  ".cm-scroller": { fontFamily: "var(--font-mono)", lineHeight: "1.6" },
  ".cm-content": { padding: "var(--space-2) 0", caretColor: "var(--color-text)" },
  ".cm-line": { padding: "0 var(--space-3) 0 var(--space-2)" },
  ".cm-cursor, .cm-dropCursor": { borderLeft: "2px solid var(--color-text)" },
  ".cm-placeholder": { color: "var(--color-text-muted)" },
  ".cm-gutters": {
    border: "0",
    backgroundColor: "var(--color-surface)",
    color: "var(--color-text-muted)",
  },
  ".cm-lineNumbers .cm-gutterElement": { minWidth: "2.5rem", padding: "0 var(--space-2) 0 var(--space-1)" },
  ".cm-activeLineGutter": { backgroundColor: "transparent", color: "var(--color-text)", fontWeight: "600" },
  "& > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, &.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground":
    { backgroundColor: "var(--color-accent-soft)", boxShadow: "inset 0 0 0 1px var(--color-selected-mark)" },
  ".cm-line ::selection, .cm-line::selection": { color: "var(--color-selected-code)" },
  ".cm-selectionMatch": { backgroundColor: "transparent", outline: "1px solid var(--color-border)" },
  ".cm-matchingBracket, &.cm-focused .cm-matchingBracket": {
    backgroundColor: "transparent",
    outline: "1px solid var(--color-control-border)",
  },
  ".cm-nonmatchingBracket, &.cm-focused .cm-nonmatchingBracket": {
    backgroundColor: "transparent",
    color: "var(--color-danger)",
  },
  ".cm-searchMatch": { backgroundColor: "transparent", outline: "1px solid var(--color-control-border)" },
  ".cm-searchMatch-selected": { backgroundColor: "var(--color-selection)", color: "var(--color-on-selection)" },

  ".cm-parameter": {
    borderRadius: "var(--radius-control)",
    backgroundColor: "var(--color-accent-soft)",
    boxShadow: "inset 0 0 0 1px var(--color-accent-edge)",
    padding: "1px 0",
  },
  ".cm-parameter *": { color: "var(--color-text)" },
  ".cm-optional": { borderBottom: "1px dashed var(--color-control-border)" },
  ".cm-malformed": { textDecoration: "underline wavy var(--color-danger)", textUnderlineOffset: "0.25em" },
  ".cm-problem": {
    backgroundColor: "var(--color-danger-soft)",
    textDecoration: "underline wavy var(--color-danger)",
    textUnderlineOffset: "0.25em",
  },
  ".cm-problem-message": {
    padding: "var(--space-1) var(--space-2)",
    borderLeft: "3px solid var(--color-danger)",
    backgroundColor: "var(--color-danger-soft)",
    fontFamily: "var(--font-sans)",
    overflowWrap: "anywhere",
  },

  ".cm-panels": { backgroundColor: "var(--color-sunken)", color: "var(--color-text)" },
  ".cm-panels-top": { borderBottom: "1px solid var(--color-border)" },
  ".cm-panel.cm-search": {
    display: "flex",
    flexWrap: "wrap",
    alignItems: "center",
    gap: "var(--space-1) var(--space-2)",
    padding: "var(--space-1) var(--space-6) var(--space-1) var(--space-2)",
    fontFamily: "var(--font-sans)",
    fontSize: "var(--text-label)",
  },
  ".cm-panel.cm-search br": { display: "none" },
  ".cm-panel.cm-search input, .cm-panel.cm-search button, .cm-panel.cm-search label": { margin: "0" },
  ".cm-panel.cm-search label": {
    display: "inline-flex",
    alignItems: "center",
    gap: "var(--space-1)",
    fontSize: "inherit",
  },
  ".cm-panel.cm-search input[type=checkbox]": { accentColor: "var(--color-emphasis)" },
  ".cm-textfield": {
    minHeight: "1.75rem",
    border: "1px solid var(--color-control-border)",
    borderRadius: "var(--radius-control)",
    backgroundColor: "var(--color-surface)",
    color: "inherit",
    fontSize: "inherit",
  },
  ".cm-button": {
    minHeight: "1.75rem",
    border: "1px solid var(--color-control-border)",
    borderRadius: "var(--radius-control)",
    backgroundColor: "var(--color-surface)",
    backgroundImage: "none",
    color: "inherit",
    fontSize: "inherit",
    textTransform: "capitalize",
    cursor: "pointer",
  },
  ".cm-button:hover": { backgroundColor: "var(--color-hover)" },
  ".cm-button:active": { backgroundImage: "none" },
  ".cm-panel.cm-search [name=close]": {
    top: "var(--space-1)",
    right: "var(--space-1)",
    width: "1.75rem",
    height: "1.75rem",
    color: "inherit",
    fontSize: "1.1rem",
    cursor: "pointer",
  },

  ".cm-tooltip": {
    border: "0",
    borderRadius: "var(--radius-panel)",
    backgroundColor: "var(--color-raised)",
    color: "var(--color-text)",
    boxShadow: "var(--shadow-popover)",
  },
  ".cm-tooltip.cm-tooltip-autocomplete > ul": {
    maxHeight: "16rem",
    maxWidth: "min(40rem, calc(100vw - 1rem))",
    padding: "var(--space-1)",
    fontFamily: "var(--font-mono)",
    fontSize: "var(--text-label)",
  },
  ".cm-tooltip.cm-tooltip-autocomplete > ul > li": {
    display: "flex",
    gap: "var(--space-4)",
    padding: "0.125rem var(--space-2)",
    borderRadius: "var(--radius-control)",
    lineHeight: "1.5",
  },
  ".cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected], .cm-tooltip-autocomplete-disabled.cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]":
    {
      backgroundColor: "var(--color-accent)",
      boxShadow: "inset 0 0 0 1px var(--color-accent-outline)",
      color: "var(--color-on-accent)",
    },
  ".cm-completionLabel": { overflow: "hidden", textOverflow: "ellipsis" },
  ".cm-completionMatchedText": { fontWeight: "700", textDecoration: "none" },
  ".cm-completionDetail": {
    marginLeft: "auto",
    color: "var(--color-text-muted)",
    fontFamily: "var(--font-sans)",
    fontSize: "var(--text-small)",
    fontStyle: "normal",
  },
  "li[aria-selected] .cm-completionDetail": { color: "inherit" },
  ".cm-tooltip.cm-completionInfo": {
    maxWidth: "18rem",
    padding: "var(--space-2) var(--space-3)",
    fontSize: "var(--text-label)",
    overflowWrap: "anywhere",
  },
});

export const theme = [appearance, syntaxHighlighting(highlighting)];
