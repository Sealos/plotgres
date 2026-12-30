import { type CSSProperties, use, useLayoutEffect, useRef, useState } from "react";

import { FigureNote } from "../charts/FigureNote";
import { LongNumber } from "../charts/LongNumber";
import { fitNote, linesOf, linesOfNumber, useRoom } from "../charts/noteRoom";
import { nullLabel } from "../charts/format";
import { usePaperWidth } from "../charts/paper";
import { PartContext, pointBelow } from "../charts/part";
import { CellLink } from "../results/links";
import { colorOf, type View, writerFor } from "../results/looks";
import { headingOf, isNumeric, limitNote, type ResultSet } from "../results/resultSet";
import { Badge } from "../ui";
import styles from "./Figures.module.css";

const mostFigures = 6;

/** One row with a few numbers is read at once, and not as a table. */
export const isFigures = ({ rowCount, columns }: ResultSet) =>
  rowCount === 1 && columns.length > 0 && columns.length <= mostFigures && columns.every(({ type }) => isNumeric(type));

/** A warning for such a row if others are missing and nobody chose this one. One that was sorted to the top, such as the latest, was chosen. */
export function warningOfFigures(result: ResultSet): string | undefined {
  const limit = limitNote(result, "table");
  return result.truncated ? "Cut at the limit, more rows exist" : limit?.isWarning === true ? limit.text : undefined;
}

/** Shorter forms of these warnings, for a small card. */
const shortWarningsOf = (result: ResultSet) =>
  result.truncated ? ["More rows exist"] : ["Chosen by the database", "Unsorted row"];

/**
 * The numbers with a warning below them. In a small card the warning is shorter, and the numbers are smaller. At the end the name of a single
 * number goes. Several numbers mean nothing without their names, so they scroll, above a warning that stays.
 */
export function FiguresWithWarning({ result, view, warning }: { result: ResultSet; view: View; warning: string }) {
  const element = useRef<HTMLDivElement>(null);
  const room = useRoom(element, { growsOnPhones: true });
  const numbers = view.columns.map((described, column) => written(view, described, column));
  const longest = numbers.reduce((most, text) => (text.length > most.length ? text : most), "");
  const { width, height, letters } = room ?? { width: 0, height: Infinity, letters: 12 };
  const padding = 2.8 * letters;
  const ofEach = Math.max(width / numbers.length - padding, letters);
  const heightOf = (size: number) => size * 1.2 * linesOfNumber(longest, ofEach, digit, size);
  const name = 1.5 * letters;
  const largest = Math.max(letters, Math.min(ofEach / (longest.length * digit), 2.5 * letters));
  // As long as everything fits as it is on a large card, nothing changes.
  const isRoomy =
    height === Infinity ||
    linesOf(warning, width - padding - letters, 0.92 * letters, 550) * 1.47 * letters +
      heightOf(largest) +
      name +
      2 * letters <=
      height;
  const texts = [warning, ...shortWarningsOf(result)];
  const around = letters;
  const note = fitNote(
    texts,
    room && { ...room, width: width - padding },
    heightOf(Math.min(largest, 1.7 * letters)) + name + around,
  );
  const left = height - note.height - around;
  const hidesNames = !isRoomy && numbers.length === 1 && left < heightOf(letters) + name;
  return (
    <div
      ref={element}
      className={styles.warned}
      data-tight={!isRoomy || undefined}
      style={
        isRoomy
          ? undefined
          : ({ "--most": `${((left - (hidesNames ? 0 : name)) / 1.2).toFixed(1)}px` } as CSSProperties)
      }
    >
      <Figures result={view} hidesNames={hidesNames} />
      <div className={styles.warning}>
        {isRoomy ? (
          <p>
            <Badge tone="warning">{warning}</Badge>
          </p>
        ) : (
          <FigureNote texts={texts} form={note.form} isWarning />
        )}
      </div>
    </div>
  );
}

/** Digits are less than this as wide as high. */
const digit = 0.64;

function written(result: View, described: View["columns"][number], column: number): string {
  const value = result.value(0, column);
  return value === null ? nullLabel : writerFor(described, result.placed[column]?.settings, false)(value);
}

/** The numbers of a single row, large, each with the name of its column. All have one size, in which the longest fits. */
export function Figures({ result, hidesNames = false }: { result: View; hidesNames?: boolean }) {
  const handler = use(PartContext);
  const figures = result.columns.map((described, column) => {
    const value = result.value(0, column);
    const settings = result.placed[column]?.settings;
    return {
      name: headingOf(described),
      text: written(result, described, column),
      color: colorOf(settings, { text: value, type: described.type }),
      address: result.link(0, column),
    };
  });
  const longest = Math.max(...figures.map(({ text }) => text.length));
  const element = useRef<HTMLDListElement>(null);
  const onPaper = usePaperWidth(element);
  /** Of one hundred parts of the width that each figure has. */
  const fitting = 100 / (longest * digit);
  return (
    <dl
      ref={element}
      className={styles.figures}
      data-figures
      style={
        {
          "--fitting":
            onPaper === undefined
              ? `${fitting.toFixed(1)}cqi`
              : `${(((onPaper / figures.length - 8) * fitting) / 100).toFixed(1)}px`,
        } as CSSProperties
      }
    >
      {figures.map(({ name, text, color, address }, column) => (
        <div key={column}>
          {hidesNames ? (
            <dt className="visually-hidden">{name}</dt>
          ) : (
            <dt>
              <Name>{name}</Name>
            </dt>
          )}
          <dd data-color={color}>
            {address !== undefined ? (
              <CellLink address={address}>
                <LongNumber>{text}</LongNumber>
              </CellLink>
            ) : handler === undefined ? (
              <LongNumber>{text}</LongNumber>
            ) : (
              <button
                type="button"
                className={styles.part}
                aria-label={`${name}: ${text}. ${handler.action}`}
                onClick={(event) => {
                  handler.choose(
                    {
                      result: result.source,
                      rows: [0],
                      places: [],
                      column: result.placed[column]?.position ?? column,
                      label: name,
                    },
                    pointBelow(event.currentTarget),
                  );
                }}
              >
                <LongNumber>{text}</LongNumber>
              </button>
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** One line. A name that does not fit is a button, which shows all of it. */
function Name({ children: name }: { children: string }) {
  const line = useRef<HTMLSpanElement>(null);
  const [isCut, setCut] = useState(false);
  const [isWhole, setWhole] = useState(false);
  useLayoutEffect(() => {
    const element = line.current;
    if (element === null) {
      return;
    }
    // Several lines say nothing about whether one would be enough.
    const observer = new ResizeObserver(() => {
      if (element.dataset.whole === undefined) {
        setCut(element.scrollWidth > element.clientWidth);
      }
    });
    observer.observe(element);
    return () => {
      observer.disconnect();
    };
    // The line is another one inside the button.
  }, [name, isCut]);
  const text = (
    <span ref={line} className={styles.name} data-whole={isWhole || undefined}>
      {name}
    </span>
  );
  return isCut ? (
    <button
      type="button"
      className={styles.whole}
      aria-expanded={isWhole}
      title={name}
      onClick={() => {
        setWhole(!isWhole);
      }}
    >
      {text}
    </button>
  ) : (
    text
  );
}
