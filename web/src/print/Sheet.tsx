import { type CSSProperties, type ReactNode, type Ref, useMemo, useState } from "react";

import type { TableColumn } from "../api/types";
import { type ChartEvents, EventsContext } from "../charts/events";
import { mostBoxes } from "../charts/boxModel";
import { mostNodes } from "../charts/sankeyModel";
import { mostSteps } from "../charts/funnelModel";
import { mostWords } from "../charts/mapParts";
import { MapMemoryContext } from "../charts/mapMemory";
import type { ChartSpec } from "../charts/model";
import { type Paper, PaperContext, paperLine } from "../charts/paper";
import { paperCells } from "../charts/paperCells";
import { PartContext } from "../charts/part";
import { ShownContext, type ShownMemory } from "../charts/shown";
import { CardResult } from "../dashboards/CardResult";
import { isFigures, warningOfFigures } from "../dashboards/Figures";
import { gap, gridColumns, rowHeight } from "../dashboards/grid";
import { arrangement, viewOf } from "../results/looks";
import type { ResultSet } from "../results/resultSet";
import { FormattedText } from "../richtext/FormattedText";
import { cx, ErrorBoundary } from "../ui";
import { bandsOf, type LaidCard } from "./layout";
import styles from "./Sheet.module.css";
import sizes from "./sizes.module.css";

export interface RowsContent {
  kind: "rows";
  result: ResultSet;
  spec: ChartSpec | undefined;
  columns?: readonly TableColumn[] | undefined;
  /** Those of this card alone. Without them, it has those of the page. */
  events?: ChartEvents | undefined;
}

/** A card of a sheet. It has nothing that the screen does not have. */
export interface PaperCard {
  key: string;
  title: string;
  description?: string | undefined;
  /** When its rows are from, in milliseconds. */
  at?: number | undefined;
  /** What the screen says against its rows. */
  warning?: string | undefined;
  /** Which filters above it do not act on it. */
  unfiltered?: string | undefined;
  place: { x: number; y: number; width: number; height: number };
  /** What somebody chose for it on the screen. */
  shown?: ShownMemory | undefined;
  content: RowsContent | { kind: "text"; text: string; isFormatted: boolean } | { kind: "note"; text: string };
}

export interface SheetProps {
  title: string;
  description?: string;
  /** The name of the open tab. */
  tab?: string | undefined;
  /** What the filters are set to, in one line. */
  filters?: string;
  /** When the numbers are from, in milliseconds. */
  at: number;
  /** What else the page says above its cards. */
  notes?: readonly string[];
  cards: readonly PaperCard[];
}

const moment = new Intl.DateTimeFormat("en", {
  day: "numeric",
  month: "short",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
  timeZoneName: "short",
});

/** "Dec 25, 2026, 14:32 GMT+1". On paper, nobody knows what "today" was. */
export const writeMoment = (at: number) => moment.format(at);

export const noAnswerYet = "This card had no result yet when it was printed.";

/** Pixels of one of the 12 columns. The sheet has 650, see Sheet.module.css. */
const columnWidth = 650 / gridColumns;
/** How many rows of a table fit on a page, below the name of the dashboard. */
const rowsOfPage = 32;
/** What a card has around its content: its title and the space to the next one. */
const around = 44;

const between = (value: number, least: number, most: number) => Math.round(Math.min(Math.max(value, least), most));

/** About how wide a pivot table or cohorts have to be, with a column for each value of their groups. */
function widthOfPivot(result: ResultSet, { type, group, series }: ChartSpec): number {
  const across =
    type === "cohort"
      ? result.columns.findIndex(({ name }) => name === "periods_later")
      : typeof group === "number"
        ? group
        : result.columns.findIndex(({ name }) => name === group);
  const found = new Set<unknown>(
    across < 0 ? [] : Array.from({ length: result.rowCount }, (_, row) => result.value(row, across)),
  );
  return type === "cohort" ? 190 + found.size * 46 : 120 + Math.max(found.size, 1) * series.length * 72;
}

/** How many different values the two ends of a Sankey diagram have, whichever has more. */
function namesOfFlows(result: ResultSet, { x, group }: ChartSpec): number {
  const count = (reference: ChartSpec["group"]) => {
    const column =
      typeof reference === "number" ? reference : result.columns.findIndex(({ name }) => name === reference);
    return column < 0
      ? 0
      : new Set(Array.from({ length: result.rowCount }, (_, row) => result.value(row, column))).size;
  };
  return Math.min(Math.max(count(x), count(group)), mostNodes);
}

type Shape = "text" | "kpi" | "figures" | "chart" | "table" | "pivot" | "funnel" | "gauge" | "boxplot" | "sankey";

function shapeOf({ content, shown }: PaperCard): Shape {
  if (content.kind !== "rows") {
    return "text";
  }
  const { spec, result, columns } = content;
  if (spec === undefined) {
    return isFigures(viewOf(result, arrangement(result.columns, columns))) && result.hasGaps !== true
      ? "figures"
      : "table";
  }
  if (shown?.read().asTable === true) {
    return "table";
  }
  return spec.type === "kpi" ||
    spec.type === "funnel" ||
    spec.type === "gauge" ||
    spec.type === "boxplot" ||
    spec.type === "sankey"
    ? spec.type
    : spec.type === "pivot" || spec.type === "cohort"
      ? "pivot"
      : "chart";
}

/** What a card gets on paper, before it is known how many share a line with it. */
function measure(card: PaperCard): LaidCard & { shape: Shape; drawing: number; rows: number } {
  const { key, place, content } = card;
  const shape = shapeOf(card);
  const inner = place.height * (rowHeight + gap) - gap - 60;
  // A sheet is about half as wide as a screen.
  const drawing = shape === "kpi" ? between(inner * 0.75, 64, 150) : between(inner * 0.75, 180, 400);
  const rows = Math.max(Math.floor(inner / paperLine) - 1, 5);
  const inColumns = (pixels: number) => between(Math.ceil(pixels / columnWidth), 3, gridColumns);
  let needs = 3;
  let height = drawing + around;
  if (shape === "chart") {
    needs = 4;
    height += 40; // Its legend and its notes.
    if (content.kind === "rows" && content.spec?.type === "regions") {
      height += Math.ceil(Math.min(content.result.rowCount, mostWords) / 4) * 16; // The numbers of the countries.
    }
    if (content.kind === "rows" && (content.spec?.type === "treemap" || content.spec?.type === "sunburst")) {
      height += Math.ceil(Math.min(content.result.rowCount, mostWords) / 6) * 16; // The names that have no room in it.
    }
  } else if (content.kind === "rows" && shape === "funnel") {
    needs = 4;
    height = around + Math.min(content.result.rowCount, mostSteps) * 48; // A line with its numbers, and its bar.
  } else if (content.kind === "rows" && shape === "boxplot") {
    needs = 5;
    height = around + 30 + Math.min(content.result.rowCount, mostBoxes) * 72; // Its name, its drawing, and two lines with its numbers.
  } else if (content.kind === "rows" && content.spec !== undefined && shape === "sankey") {
    needs = 8; // The names stand between the layers.
    height = around + 40 + Math.max(drawing, namesOfFlows(content.result, content.spec) * 28);
  } else if (content.kind === "rows" && shape === "gauge") {
    // Its half circle, three lines, and its ranges, of which two fit beside each other.
    height = around + 170 + Math.ceil((content.spec?.ranges?.length ?? 0) / 2) * 20;
  } else if (shape === "kpi") {
    needs = 2;
  } else if (content.kind === "rows" && shape === "figures") {
    needs = Math.min(Math.ceil(1.6 * content.result.columns.length), gridColumns);
    height = around + (warningOfFigures(content.result) === undefined ? 50 : 72); // With its note.
  } else if (content.kind === "rows" && shape === "table") {
    const cells = paperCells(viewOf(content.result, arrangement(content.result.columns, content.columns)));
    needs = inColumns(cells.width(rowsOfPage));
    height = around + (Math.min(cells.lines(rowsOfPage), rows) + 2) * paperLine;
  } else if (content.kind === "rows" && content.spec !== undefined && shape === "pivot") {
    needs = inColumns(widthOfPivot(content.result, content.spec));
    height = around + (rows + 3) * paperLine;
  } else if (content.kind !== "rows") {
    height = around + Math.ceil(content.text.length / (place.width * 8)) * 18;
  }
  return { key, ...place, needs, paperHeight: height, shape, drawing, rows };
}

/** Differences below this say nothing: the cards of a dashboard run one after the other. In milliseconds. */
const sameTime = 60_000;

/** A dashboard on paper. usePrinting draws it beside the page, where nobody sees it before it is printed. */
export function DashboardSheet({ cards, ...heading }: Omit<SheetProps, "at">) {
  /** For a sheet without any rows. */
  const [now] = useState(() => Date.now());
  const newest = Math.max(...cards.map(({ at }) => at ?? 0));
  const bands = useMemo(() => {
    const laid = new Map(cards.map((card) => [card.key, { card, ...measure(card) }]));
    return bandsOf([...laid.values()]).map((band) =>
      band.flatMap((at) => laid.get(at.key) ?? []).map((each, index) => ({ ...each, at: band[index] })),
    );
  }, [cards]);
  return (
    <>
      <SheetHeading {...heading} at={newest > 0 ? newest : now} />
      {bands.map((band, index) => (
        <div key={index} className={styles.band}>
          {band.map(
            ({ card, at, drawing, rows }) =>
              at && (
                <div
                  key={card.key}
                  className={styles.place}
                  style={
                    {
                      gridColumn: `${String(at.column)} / span ${String(at.span)}`,
                      gridRow: `${String(at.row)} / span ${String(at.rows)}`,
                    } satisfies CSSProperties
                  }
                >
                  <SheetCard
                    card={card}
                    isOld={card.at !== undefined && newest - card.at > sameTime}
                    height={drawing}
                    rows={band.length === 1 ? rowsOfPage : rows}
                  />
                </div>
              ),
          )}
        </div>
      ))}
    </>
  );
}

/** The answer of a question on paper. A table can go on for several pages. */
export function QuestionSheet({
  content,
  shown,
  ...heading
}: Omit<SheetProps, "cards"> & { content: PaperCard["content"]; shown: ShownMemory }) {
  return (
    <>
      <SheetHeading {...heading} />
      <SheetCard
        card={{ key: "", title: "", place: { x: 0, y: 0, width: gridColumns, height: 1 }, shown, content }}
        name={heading.title}
        height={420}
        rows={500}
      />
    </>
  );
}

function SheetHeading({ title, description = "", tab, filters = "", at, notes = [] }: Omit<SheetProps, "cards">) {
  return (
    <header className={styles.heading}>
      {title !== "" && <h1>{title}</h1>}
      {tab !== undefined && <p className={styles.tab}>{tab}</p>}
      {description !== "" && <p>{description}</p>}
      {filters !== "" && <p className={styles.filters}>{filters}</p>}
      <p>{`As of ${writeMoment(at)}`}</p>
      {notes.map((note) => (
        <p key={note}>{note}</p>
      ))}
    </header>
  );
}

function SheetCard({
  card: { title, description = "", at, warning, unfiltered, shown, content },
  isOld = false,
  name = title,
  height,
  rows,
}: {
  card: PaperCard;
  /** Whether its rows are older than what stands at the top. */ isOld?: boolean;
  name?: string;
  height: number;
  rows: number;
}) {
  const paper = useMemo<Paper>(() => ({ kind: "paper", height, rows }), [height, rows]);
  return (
    <section className={styles.card} aria-label={name === "" ? "Text" : name}>
      {(title !== "" || description !== "" || isOld || warning !== undefined || unfiltered !== undefined) && (
        <header>
          {title !== "" && <h2>{title}</h2>}
          {description !== "" && <p>{description}</p>}
          {isOld && at !== undefined && <p>{`From ${writeMoment(at)}`}</p>}
          {warning !== undefined && <p>{warning}</p>}
          {unfiltered !== undefined && <p>{unfiltered}</p>}
        </header>
      )}
      {content.kind === "note" ? (
        <p className={styles.note}>{content.text}</p>
      ) : content.kind === "text" ? (
        content.isFormatted ? (
          <FormattedText text={content.text} titled={title !== ""} />
        ) : (
          <p className={styles.text}>{content.text}</p>
        )
      ) : (
        <ErrorBoundary title="This card cannot be shown" resetKey={content.result}>
          <OnPaper paper={paper} shown={shown}>
            <WithOwnEvents events={content.events}>
              <CardResult result={content.result} spec={content.spec} columns={content.columns} title={name} />
            </WithOwnEvents>
          </OnPaper>
        </ErrorBoundary>
      )}
    </section>
  );
}

function WithOwnEvents({ events, children }: { events: ChartEvents | undefined; children: ReactNode }) {
  return events === undefined ? children : <EventsContext value={events}>{children}</EventsContext>;
}

/** Tells what is inside that nobody can press or point there, and what somebody chose on the screen. */
export function OnPaper({
  paper,
  shown,
  children,
}: {
  paper: Paper;
  shown: ShownMemory | undefined;
  children: ReactNode;
}) {
  const map = useMemo(() => shown && { read: shown.map.read, keep: () => undefined }, [shown]);
  return (
    <PaperContext value={paper}>
      <ShownContext value={shown}>
        <MapMemoryContext value={map}>
          <PartContext value={undefined}>{children}</PartContext>
        </MapMemoryContext>
      </ShownContext>
    </PaperContext>
  );
}

/** The sheet itself, in the colours of paper. The browser prints it, and nothing else of the page. */
export function Sheet({ ref, children }: { ref: Ref<HTMLDivElement>; children: ReactNode }) {
  return (
    <div
      ref={ref}
      aria-hidden="true"
      inert
      data-sheet-of-paper
      data-theme-colors
      data-paper
      className={cx(sizes.sizes, styles.sheet)}
    >
      {children}
    </div>
  );
}
