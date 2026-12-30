import type { TableColumn, TableLink } from "../api/types";
import { type Column, columnNames, newPlaces } from "../builder/definition";
import { inTableOrder, leadsToDashboard } from "../results/looks";

/** A column of which nobody changed anything. */
export const plainColumn = (column: string): TableColumn => ({
  column,
  label: "",
  hidden: false,
  width: null,
  number_style: "auto",
  decimals: null,
  number_prefix: "",
  number_suffix: "",
  date_style: "auto",
  link: null,
  colors: [],
});

const isPlain = (settings: TableColumn) => JSON.stringify(settings) === JSON.stringify(plainColumn(settings.column));

interface Listed {
  /** Those with a name of their own, in the order of the table. */
  columns: readonly TableColumn[];
  /** One for each name that several columns have. Nobody knows which one is meant, so they can only be hidden, all together. */
  shared: readonly TableColumn[];
  /** The settings of columns that the result does not have. */
  gone: readonly TableColumn[];
}

/** What the settings are about. */
export function listed(names: readonly string[], settings: readonly TableColumn[]): Listed {
  const counts = new Map<string, number>();
  for (const name of names.filter((each) => each !== "")) {
    counts.set(name, (counts.get(name) ?? 0) + 1);
  }
  return {
    columns: inTableOrder(names, settings).flatMap(({ position, settings: own }) => {
      const name = names[position] ?? "";
      return own !== undefined ? [own] : counts.get(name) === 1 ? [plainColumn(name)] : [];
    }),
    shared: [...counts].flatMap(([name, count]) =>
      count === 1 ? [] : [settings.find(({ column }) => column === name) ?? plainColumn(name)],
    ),
    gone: settings.filter(({ column }) => !counts.has(column)),
  };
}

/** What has to be saved of them: only columns with settings, unless some were moved. So a query can get other columns later. */
export function toSave(names: readonly string[], { columns, shared, gone }: Listed): readonly TableColumn[] {
  const changed = columns.filter((each) => !isPlain(each));
  const orderOf = (settings: readonly TableColumn[]) =>
    listed(names, settings)
      .columns.map(({ column }) => column)
      .join("\0");
  return [
    ...(orderOf(changed) === orderOf(columns) ? changed : columns),
    ...shared.filter((each) => !isPlain(each)),
    ...gone,
  ];
}

/** Without what only answers of the server have, to compare and to send them. */
export const toSent = (settings: readonly TableColumn[]): readonly TableColumn[] =>
  settings.map((each) => ({
    ...each,
    link: each.link && {
      ...each.link,
      dashboard_name: null,
      filters: each.link.filters.map(({ filter_id, column }) => ({ filter_id, column })),
    },
  }));

/** For a copy: the server takes no new link to a dashboard that cannot be opened. */
export const withoutBrokenLinks = (settings: readonly TableColumn[]): readonly TableColumn[] =>
  settings.map((each) =>
    each.link?.kind === "dashboard" && !leadsToDashboard(each.link) ? { ...each, link: null } : each,
  );

const mapLink = (link: TableLink | null, nameOf: (name: string) => string): TableLink | null =>
  link && {
    ...link,
    url: link.url.replace(/\{\{(.+?)\}\}/g, (_, name: string) => `{{${nameOf(name)}}}`),
    filters: link.filters.map((filter) => ({ ...filter, column: nameOf(filter.column) })),
  };

/** The settings after the columns of a built question changed, which can give them other names. See followColumns. `taken` are names that the result has besides. */
export function followTable(
  settings: readonly TableColumn[],
  before: readonly Column[],
  after: readonly Column[],
  taken: readonly string[] = [],
): readonly TableColumn[] {
  if (settings.length === 0 || before === after) {
    return settings;
  }
  const names = columnNames(after, taken);
  const places = newPlaces(before, after);
  const renamed = new Map(columnNames(before, taken).map((name, index) => [name, names[places[index] ?? -1]]));
  const nameOf = (name: string) => renamed.get(name) ?? (names.includes(name) ? undefined : name);
  const next = settings.flatMap((each) => {
    const column = nameOf(each.column);
    return column === undefined ? [] : [{ ...each, column, link: mapLink(each.link, (name) => nameOf(name) ?? name) }];
  });
  return JSON.stringify(next) === JSON.stringify(settings) ? settings : next;
}
