import type { ColumnShares } from "./paper";

/** Gives the columns of a table on paper the widths that were measured. See fixedTable for the table itself. */
export const FixedColumns = ({ shares }: { shares: ColumnShares | undefined }) =>
  shares === undefined ? null : (
    <colgroup>
      {shares.columns.map((share, index) => (
        <col key={index} style={{ width: `${share.toFixed(3)}%` }} />
      ))}
    </colgroup>
  );
