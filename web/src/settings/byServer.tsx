import type { ReactNode } from "react";

/** The title of what is folded away because it can only be read here. */
export const fromVariables = "Values from environment variables";

/** What a setting does, and only then the variable of the server that decides it, if one does. */
export const explained = (text: ReactNode, variable: string | false): ReactNode =>
  variable === false ? text : <>{text} It is set where Plotgres runs, with <code>{variable}</code>, so it cannot be changed here.</>;

/** What the settings of sign-in providers are, by the end of their variables. */
const providerSettings: readonly (readonly [end: string, name: string])[] = [
  ["_CLIENT_ID", "Plotgres at the provider"],
  ["_CLIENT_SECRET", "Secret for the provider"],
  ["_CLIENT_SECRET_FILE", "File with the secret for the provider"],
  ["_ISSUER", "Address of the provider"],
  ["_TENANTS", "Organizations that may sign in"],
  ["_ALLOWED_DOMAINS", "Domains of emails that may sign in"],
  ["_DEFAULT_ROLE", "Role of new people"],
  ["_GROUPS_CLAIM", "Where the groups of a person are"],
  ["_GROUPS_ATTRIBUTE", "Where the groups of a person are"],
  ["_ADMINISTRATOR_GROUPS", "Groups whose people are administrators"],
  ["_EDITOR_GROUPS", "Groups whose people are editors"],
  ["_VIEWER_GROUPS", "Groups whose people are viewers"],
  ["_GROUPS_SCOPE", "What to ask for to get the groups"],
  ["_METADATA_URL", "Address of the provider's metadata"],
  ["_METADATA_FILE", "File with the provider's metadata"],
  ["_ENTITY_ID", "Name of Plotgres at the provider"],
  ["_EMAIL_ATTRIBUTE", "Where the email of a person is"],
  ["_NAME_ATTRIBUTE", "Where the name of a person is"],
  ["_ID_ATTRIBUTE", "Where the identifier of a person is"],
  ["_NAME", "Name on the button"],
];

/** Words for a variable of a provider. A newer server can have one that this page does not know. */
export const nameOfSetting = (variable: string): string => providerSettings.find(([end]) => variable.endsWith(end))?.[1] ?? "Another setting";
