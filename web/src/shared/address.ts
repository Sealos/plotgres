import { readList, writeList } from "../sql/several";

/**
 * The address of a public link is /shared#<token>, or /embed#<token> inside of other sites.
 * The values of filters can follow, as in #<token>?city=Oslo. All of this is after the #, so
 * browsers send it neither to a server nor to another site.
 */
export interface SharedAddress {
  token: string;
  values: Readonly<Record<string, string>>;
}

export function readAddress(hash: string): SharedAddress {
  const [token = "", ...rest] = hash.replace(/^#/, "").split("?");
  const query = new URLSearchParams(rest.join("?"));
  // Several values of one filter are there one after the other.
  return { token, values: Object.fromEntries([...new Set(query.keys())].flatMap((name) => {
    const all = query.getAll(name).filter((value) => value !== "");
    return all.length === 0 ? [] : [[name, all.length === 1 ? (all[0] ?? "") : writeList(all)]];
  })) };
}

export function writeAddress({ token, values }: SharedAddress): string {
  const query = new URLSearchParams(Object.entries(values).flatMap(([name, value]) => readList(value).map((each) => [name, each]))).toString();
  return `#${token}${query === "" ? "" : `?${query}`}`;
}
