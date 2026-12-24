import type { Named } from "../api/types";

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
  /** Whether there cannot be one, because the dashboard is in a personal folder. */
  private: boolean;
  /** What visitors of a new link could not change, because it takes only the values of a list: also if the link shows the lists? */
  fixed_filters: readonly { name: string; /** For a link to only this card, or null for one to the whole dashboard. */ card_id: string | null; with_lists: boolean }[];
  /** The cards whose data they would never see, because it needs a value that they could not choose. */
  blocked_cards: readonly { card_id: string; with_lists: boolean }[];
  /** Those of the person. Administrators get all. */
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
