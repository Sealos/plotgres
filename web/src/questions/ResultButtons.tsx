import { takesTyped } from "../editor/settling";
import type { FileFormat } from "../runs/run";
import { Button } from "../ui";

/** The buttons above the rows of a question: how the table looks, and the files. */
export function ResultButtons({ exporting, onExport, columns }: {
  exporting: boolean;
  onExport: (format: FileFormat) => void;
  /** Opens and closes the settings of the table. Absent where nobody can change them. */
  columns?: { open: boolean; onOpen: (open: boolean) => void } | undefined;
}) {
  return (
    <>
      {columns !== undefined && <Button variant="quiet" icon="administration" aria-expanded={columns.open} onClick={() => { columns.onOpen(!columns.open); }}>Columns</Button>}
      <Button {...takesTyped} variant="quiet" pending={exporting} onClick={() => { onExport("xlsx"); }}>Export to Excel</Button>
      <Button {...takesTyped} variant="quiet" pending={exporting} onClick={() => { onExport("csv"); }}>Export as CSV</Button>
    </>
  );
}
