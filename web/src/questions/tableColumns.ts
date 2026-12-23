import type { TableColumn, TableLink } from "../api/types";
import { type Column, columnNames, newPlaces } from "../builder/definition";
import { inTableOrder, leadsToDashboard } from "../results/looks";

/** A column of which nobody changed anything. */
export const plainColumn = (column: string): TableColumn => ({
  column, label: "", hidden: false, width: null, number_style: "auto", decimals: null, number_prefix: "", number_suffix: "", date_style: "auto", link: null, colors: [],
});

const isPlain = (settings: TableColumn) => JSON.stringify(settings) === JSON.stringify(plainColumn(settings.column));

const hasNameOfItsOwn = (names: readonly string[]) => (name: string) => name !== "" && names.filter((other) => other === name).length === 1;

/**
 * What the settings are about: each column of the result that has a name of its own, in the order of the table. `gone` are the
 * settings of columns that the result does not have.
 */
export function listed(names: readonly string[], settings: readonly TableColumn[]): { columns: readonly TableColumn[]; gone: readonly TableColumn[] } {
  const isNamed = hasNameOfItsOwn(names);
  return {
    columns: inTableOrder(names, settings).flatMap(({ position, settings: own }) => {
      const name = names[position] ?? "";
      return own !== undefined ? [own] : isNamed(name) ? [plainColumn(name)] : [];
    }),
    gone: settings.filter(({ column }) => !isNamed(column)),
  };
}

/** What has to be saved of them: only columns with settings, unless some were moved. So a query can get other columns later. */
export function toSave(names: readonly string[], { columns, gone }: ReturnType<typeof listed>): readonly TableColumn[] {
  const changed = columns.filter((each) => !isPlain(each));
  const orderOf = (settings: readonly TableColumn[]) => listed(names, settings).columns.map(({ column }) => column).join("\0");
  return [...(orderOf(changed) === orderOf(columns) ? changed : columns), ...gone];
}

/** Without what only answers of the server have, to compare and to send them. */
export const toSent = (settings: readonly TableColumn[]): readonly TableColumn[] =>
  settings.map((each) => ({
    ...each,
    link: each.link && { ...each.link, dashboard_name: null, filters: each.link.filters.map(({ filter_id, column }) => ({ filter_id, column })) },
  }));

/** For a copy: the server takes no new link to a dashboard that cannot be opened. */
export const withoutBrokenLinks = (settings: readonly TableColumn[]): readonly TableColumn[] =>
  settings.map((each) => (each.link?.kind === "dashboard" && !leadsToDashboard(each.link) ? { ...each, link: null } : each));

const mapLink = (link: TableLink | null, nameOf: (name: string) => string): TableLink | null =>
  link && {
    ...link,
    url: link.url.replace(/\{\{(.+?)\}\}/g, (_, name: string) => `{{${nameOf(name)}}}`),
    filters: link.filters.map((filter) => ({ ...filter, column: nameOf(filter.column) })),
  };

/** The settings after the columns of a built question changed, which can give them other names. See followColumns. */
export function followTable(settings: readonly TableColumn[], before: readonly Column[], after: readonly Column[]): readonly TableColumn[] {
  if (settings.length === 0 || before === after) {
    return settings;
  }
  const names = columnNames(after);
  const places = newPlaces(before, after);
  const renamed = new Map(columnNames(before).map((name, index) => [name, names[places[index] ?? -1]]));
  const nameOf = (name: string) => renamed.get(name) ?? (names.includes(name) ? undefined : name);
  const next = settings.flatMap((each) => {
    const column = nameOf(each.column);
    return column === undefined ? [] : [{ ...each, column, link: mapLink(each.link, (name) => nameOf(name) ?? name) }];
  });
  return JSON.stringify(next) === JSON.stringify(settings) ? settings : next;
}
