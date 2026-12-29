import { type LoaderFunctionArgs, replace } from "react-router";

import { storageName } from "../address";

const key = storageName("connect");

/**
 * What an application asks for comes in the address. It stays in this tab, so that it is still there after a sign-in
 * through a provider, which takes only a short address to return to, and it does not stay in the history. The loader
 * of the page returns it.
 */
export function keepRequest({ request }: LoaderFunctionArgs): string | Response {
  const query = new URL(request.url).search.slice(1);
  try {
    if (query === "") {
      return sessionStorage.getItem(key) ?? "";
    }
    sessionStorage.setItem(key, query);
  } catch {
    return query; // Storage is blocked, so it stays in the address.
  }
  return replace("/connect");
}

/** Once it is decided, so that going back does not ask again. */
export function forgetRequest() {
  try {
    sessionStorage.removeItem(key);
  } catch {
    // Storage is blocked, so there is nothing.
  }
}
