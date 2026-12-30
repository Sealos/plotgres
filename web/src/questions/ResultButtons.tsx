import { takesTyped } from "../editor/settling";
import type { FileFormat } from "../runs/run";
import { Button, IconButton, useWide } from "../ui";

/** The buttons above the rows of a question: how the table looks, and the files. */
export function ResultButtons({
  exporting,
  onExport,
  columns,
}: {
  exporting: boolean;
  onExport: (format: FileFormat) => void;
  /** Opens and closes the settings of the table. Absent where nobody can change them. */
  columns?: { open: boolean; onOpen: (open: boolean) => void } | undefined;
}) {
  // A phone has the tabs in the same line, so the words are short there.
  const wide = useWide();
  const toggle = columns && {
    icon: "administration" as const,
    "aria-expanded": columns.open,
    onClick: () => {
      columns.onOpen(!columns.open);
    },
  };
  return (
    <>
      {toggle &&
        (wide ? (
          <Button variant="quiet" {...toggle}>
            Columns
          </Button>
        ) : (
          <IconButton label="Columns" {...toggle} />
        ))}
      <Button
        {...takesTyped}
        variant="quiet"
        pending={exporting}
        aria-label={wide ? undefined : "Export as Excel"}
        onClick={() => {
          onExport("xlsx");
        }}
      >
        {wide ? "Export as Excel" : "Excel"}
      </Button>
      <Button
        {...takesTyped}
        variant="quiet"
        pending={exporting}
        aria-label={wide ? undefined : "Export as CSV"}
        onClick={() => {
          onExport("csv");
        }}
      >
        {wide ? "Export as CSV" : "CSV"}
      </Button>
    </>
  );
}
