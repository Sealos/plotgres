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
  return { token, values: Object.fromEntries([...new URLSearchParams(rest.join("?"))].filter(([, value]) => value !== "")) };
}

export function writeAddress({ token, values }: SharedAddress): string {
  const query = new URLSearchParams(Object.entries(values).filter(([, value]) => value !== "")).toString();
  return `#${token}${query === "" ? "" : `?${query}`}`;
}
