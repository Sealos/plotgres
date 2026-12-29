import { storageName } from "../address";

// A provider with SAML sends its answer as a form, not in the address. The page that receives
// it, internal/saml/continue.js on the server, leaves it here for this tab.
const key = storageName("saml");

/** The answer that waits. Without one, its parts are empty and the server says what is wrong. */
export function samlAnswer(): { response: string; state: string } {
  const answer = { response: "", state: "" };
  try {
    const stored: unknown = JSON.parse(sessionStorage.getItem(key) ?? "{}");
    const { response, state } = stored as Record<string, unknown>;
    if (typeof response === "string" && typeof state === "string") {
      return { response, state };
    }
  } catch {
    // Storage is blocked, or something else wrote to it.
  }
  return answer;
}

export function forgetSamlAnswer() {
  try {
    sessionStorage.removeItem(key);
  } catch {
    // Storage is blocked, so there is nothing.
  }
}
