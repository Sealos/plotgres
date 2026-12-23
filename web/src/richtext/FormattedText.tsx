import { type ComponentType, Fragment, type ReactNode, useMemo } from "react";

import styles from "./FormattedText.module.css";
import { type Block, parse, type Span } from "./parse";

/** Draws a link. The address is one that isAddress accepts. */
export type TextLink = ComponentType<{ address: string; children: ReactNode }>;

/** In a new tab of the browser. The page that opens cannot reach this one, and does not learn its address. */
const OutsideLink: TextLink = ({ address, children }) => <a href={address} target="_blank" rel="noopener noreferrer">{children}</a>;

/** A text with the part of Markdown that parse.ts knows. Only elements are made here, so it cannot bring any HTML. */
export function FormattedText({ text, link = OutsideLink }: { text: string; link?: TextLink }) {
  const blocks = useMemo(() => parse(text), [text]);
  // The order never changes without the text.
  return <div className={styles.text}>{blocks.map((block, index) => <BlockView key={index} block={block} link={link} />)}</div>;
}

/** Below the name of the dashboard and the title of a card. */
const headings = ["h3", "h4", "h5"] as const;

function BlockView({ block: { kind, level = 1, start, lines }, link }: { block: Block; link: TextLink }) {
  const items = lines.map((line, index) => ({ index, content: <Line line={line} link={link} /> }));
  switch (kind) {
    case "heading": {
      const Heading = headings[level - 1] ?? "h5";
      return <Heading>{items[0]?.content}</Heading>;
    }
    case "bullets":
      return <ul>{items.map(({ index, content }) => <li key={index}>{content}</li>)}</ul>;
    case "numbers":
      return <ol start={start}>{items.map(({ index, content }) => <li key={index}>{content}</li>)}</ol>;
    case "paragraph":
      return <p>{items[0]?.content}</p>;
  }
}

/** A link is one link also if a part of it is bold. */
function Line({ line, link: Link }: { line: readonly Span[]; link: TextLink }) {
  const parts: { address: string | undefined; spans: Span[] }[] = [];
  for (const span of line) {
    const last = parts.at(-1);
    if (last !== undefined && last.address === span.link) {
      last.spans.push(span);
    } else {
      parts.push({ address: span.link, spans: [span] });
    }
  }
  return parts.map(({ address, spans }, index) => {
    const content = spans.map((span, place) => <Fragment key={place}>{drawn(span)}</Fragment>);
    return address === undefined ? <Fragment key={index}>{content}</Fragment> : <Link key={index} address={address}>{content}</Link>;
  });
}

function drawn({ text, bold, italic, code }: Span): ReactNode {
  let content: ReactNode = text;
  if (code === true) {
    content = <code>{content}</code>;
  }
  if (italic === true) {
    content = <em>{content}</em>;
  }
  return bold === true ? <strong>{content}</strong> : content;
}
