import type { ReactNode } from "react";

/** The title of what is folded away because it can only be read here. */
export const fromVariables = "Values from environment variables";

/** What a setting does, and only then the variable of the server that decides it, if one does. */
export const explained = (text: ReactNode, variable: string | false): ReactNode =>
  variable === false ? (
    text
  ) : (
    <>
      {text} It is set on the server, with <code>{variable}</code>, so it cannot be changed here.
    </>
  );

/** What the settings of sign-in providers are, by the end of their variables. */
const providerSettings: readonly (readonly [end: string, name: string])[] = [
  ["_CLIENT_ID", "Client ID"],
  ["_CLIENT_SECRET", "Client secret"],
  ["_CLIENT_SECRET_FILE", "File with the client secret"],
  ["_ISSUER", "Issuer URL"],
  ["_TENANTS", "Organizations that may sign in"],
  ["_ALLOWED_DOMAINS", "Domains of emails that may sign in"],
  ["_DEFAULT_ROLE", "Role of new people"],
  ["_GROUPS_CLAIM", "Groups claim"],
  ["_GROUPS_ATTRIBUTE", "Groups attribute"],
  ["_ADMINISTRATOR_GROUPS", "Groups whose people are administrators"],
  ["_EDITOR_GROUPS", "Groups whose people are editors"],
  ["_VIEWER_GROUPS", "Groups whose people are viewers"],
  ["_GROUPS_SCOPE", "Groups scope"],
  ["_METADATA_URL", "Metadata URL"],
  ["_METADATA_FILE", "File with the metadata"],
  ["_ENTITY_ID", "Entity ID of Plotgres"],
  ["_EMAIL_ATTRIBUTE", "Email attribute"],
  ["_NAME_ATTRIBUTE", "Name attribute"],
  ["_ID_ATTRIBUTE", "Identifier attribute"],
  ["_NAME", "Name on the button"],
];

/** Words for a variable of a provider. A newer server can have one that this page does not know. */
export const nameOfSetting = (variable: string): string =>
  providerSettings.find(([end]) => variable.endsWith(end))?.[1] ?? "Another setting";
