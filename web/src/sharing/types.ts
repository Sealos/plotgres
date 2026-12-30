import type { Named } from "../api/types";
import type { ChosenEvent } from "../events/types";

type Source = "environment" | "app";

/** Whether there are public links, and which sites may show them. */
export interface SharingSettings {
  enabled: boolean;
  /** Who decided it: the environment of the server, or an administrator here. */
  enabled_source: Source;
  embed_origins: readonly string[];
  embed_origins_source: Source;
}

/** A public link, without its token: that is only in the answer that made it. */
export interface ShareLink {
  id: string;
  dashboard: Named;
  /** null for the whole dashboard. */
  card_id: string | null;
  /** With whose access it runs. */
  created_by: Named;
  created_at: string;
  /** null for one without an end. */
  expires_at: string | null;
  /** Whether visitors see the values of the lists of the filters. */
  show_lists?: boolean;
  /** The events that visitors see on charts over time. */
  events?: readonly ChosenEvent[];
  /** False if it is too old, or if its maker may not share any more. */
  works: boolean;
  /** Why nobody sees its dashboard through it for now: it is private, or in the archive. */
  stopped: "private" | "archive" | null;
}

/** What an editor gets about one dashboard. */
export interface DashboardSharing {
  enabled: boolean;
  embed_origins: readonly string[];
  /** Whether somebody made a link that works. */
  public: boolean;
  /** Whether another site can show it now with signed tokens. */
  embedded?: boolean;
  /** Whether there cannot be one, because the dashboard is in a personal folder. */
  private: boolean;
  /** What visitors of a new link could not change, because it takes only the values of a list: also if the link shows the lists? */
  fixed_filters: readonly {
    name: string;
    /** For a link to only this card, or null for one to the whole dashboard. */ card_id: string | null;
    with_lists: boolean;
  }[];
  /** The cards whose data they would never see, because it needs a value that they could not choose. */
  blocked_cards: readonly { card_id: string; with_lists: boolean }[];
  /** Those that the person can revoke: their own, or all as the owner of the dashboard or an administrator. */
  links: readonly ShareLink[];
}

export interface CreatedLink {
  link: ShareLink;
  token: string;
}

export interface ShareLinkPage {
  links: readonly ShareLink[];
  next_before: string | null;
}

export const sharingPath = "/api/sharing";
export const linksPath = "/api/share-links";
/** Which tables a link to it would use. */
export const dashboardTablesPath = (dashboardId: string) => `/api/dashboards/${dashboardId}/public-tables`;
export const linkTablesPath = (linkId: string) => `${linksPath}/${linkId}/tables`;
export const dashboardLinksPath = (dashboardId: string) => `/api/dashboards/${dashboardId}/share-links`;

/** A key with which another site signs tokens, without its secret. */
export interface EmbedKey {
  id: string;
  name: string;
  /** null if that person is gone. */
  created_by: Named | null;
  created_at: string;
  last_used_at: string | null;
  /** False if the server does not have the key with which it was encrypted. */
  readable: boolean;
}

export interface CreatedEmbedKey {
  key: EmbedKey;
  secret: string;
}

/** Whether other sites can show dashboards with signed tokens, and all about it. */
export interface EmbeddingSettings {
  enabled: boolean;
  enabled_source: Source;
  embed_origins: readonly string[];
  keys: readonly EmbedKey[];
  embeds: readonly { id: string; dashboard: Named; saved_by: Named; saved_at: string; works: boolean }[];
  /** Whether a new key needs the password of the administrator. */
  needs_password: boolean;
  /** Whether it also needs a code of their second factor. */
  needs_code?: boolean;
}

export interface EmbedFilter {
  /** null if it was deleted, or is hidden. */
  filter_id: string | null;
  signed: boolean;
  /** What the token calls a signed one. Absent if this person may not know it. */
  name?: string;
  /** Whether the dashboard hides the filter from this person. */
  hidden?: boolean;
}

/** How other sites show one dashboard. */
export interface Embed {
  id: string;
  /** The events that visitors see on charts over time. */
  events?: readonly ChosenEvent[];
  /** With whose access it runs. */
  saved_by: Named;
  saved_at: string;
  works: boolean;
  /** Those that are not here keep their default and are not shown. */
  filters: readonly EmbedFilter[];
  /** Cards that visitors do not get, with the signed filters that do not act on them. */
  left_out: readonly { card_id: string; filters: readonly string[]; has_hidden?: boolean }[];
  /** Whether this person may stop it. */
  removable: boolean;
}

/** What an editor gets about one dashboard and other sites. */
export interface DashboardEmbedding {
  enabled: boolean;
  embed_origins: readonly string[];
  private: boolean;
  filters: readonly { id: string; name: string; title: string }[];
  embed: Embed | null;
}

export const embeddingPath = "/api/embedding";
export const embedKeysPath = `${embeddingPath}/keys`;
export const dashboardEmbedPath = (dashboardId: string) => `/api/dashboards/${dashboardId}/embed`;
