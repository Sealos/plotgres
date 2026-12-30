import { useEffect, useMemo, useRef } from "react";
import { createPortal } from "react-dom";

import type { TableColumn } from "../api/types";
import { saveFile } from "../app/saveFile";
import { Chart } from "../charts/Chart";
import { kindOf } from "../charts/kinds";
import type { ChartSpec } from "../charts/model";
import type { Paper } from "../charts/paper";
import { pictureRatio } from "../charts/PaperCanvas";
import type { ShownMemory } from "../charts/shown";
import type { ResultSet } from "../results/resultSet";
import { cx } from "../ui";
import styles from "./ChartPicture.module.css";
import { whenDrawn } from "./drawn";
import { OnPaper } from "./Sheet";
import sizes from "./sizes.module.css";
import { toCanvas } from "./toCanvas";

/** A name that every system takes for a file. */
export const fileNameOf = (title: string) =>
  `${
    title
      .replace(/[\u0000-\u001f\\/:*?"<>|]+/g, " ")
      .replace(/\s+/g, " ")
      .trim()
      .replace(/^\.+/, "")
      .slice(0, 100)
      .trim() || "Chart"
  }.png`;

const drawn: Paper = { kind: "picture", height: 430, rows: 0 };
/** A single number needs less. */
const drawnNumber: Paper = { ...drawn, height: 240 };

interface ChartPictureProps {
  result: ResultSet;
  spec: ChartSpec;
  title: string;
  columns: readonly TableColumn[] | undefined;
  shown: ShownMemory;
  /** Called once the file is saved, or with whether it failed. */
  onDone: (failed: boolean) => void;
}

/** Draws a chart once more beside the page, with its title and in the colours of the screen, and saves it as a file. */
export default function ChartPicture({ result, spec, title, columns, shown, onDone }: ChartPictureProps) {
  const element = useRef<HTMLDivElement>(null);
  const done = useRef(onDone);
  useEffect(() => {
    done.current = onDone;
  });
  useEffect(() => {
    let isGone = false;
    /** Asked after each wait. */
    const isOver = () => isGone;
    const save = async () => {
      if (element.current === null) {
        return;
      }
      await whenDrawn(element.current);
      if (isOver()) {
        return;
      }
      const canvas = await toCanvas(element.current, pictureRatio);
      const file = await new Promise<Blob | null>((resolve) => {
        canvas.toBlob(resolve, "image/png");
      });
      if (file === null) {
        throw new Error("The browser made no picture");
      }
      if (!isOver()) {
        saveFile(file, fileNameOf(title));
        done.current(false);
      }
    };
    save().catch(() => {
      if (!isOver()) {
        done.current(true);
      }
    });
    return () => {
      isGone = true;
    };
  }, [title]);
  const chart = useMemo(
    () => <Chart result={result} spec={spec} label={title} columns={columns} />,
    [result, spec, title, columns],
  );
  return createPortal(
    <div ref={element} aria-hidden="true" inert className={cx(sizes.sizes, styles.picture)}>
      {title !== "" && <h2>{title}</h2>}
      <OnPaper paper={kindOf(spec.type).rows === 1 ? drawnNumber : drawn} shown={shown}>
        {chart}
      </OnPaper>
    </div>,
    document.body,
  );
}
