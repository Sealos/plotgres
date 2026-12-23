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
  /** False if it is too old, or if its maker may not share any more. */
  works: boolean;
}

/** What an editor gets about one dashboard. */
export interface DashboardSharing {
  enabled: boolean;
  embed_origins: readonly string[];
  /** Whether somebody made a link that works. */
  public: boolean;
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
export const dashboardLinksPath = (dashboardId: string) => `/api/dashboards/${dashboardId}/share-links`;
