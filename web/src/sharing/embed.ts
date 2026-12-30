export type EmbedTheme = "system" | "light" | "dark";

const escape = (text: string) => text.replaceAll("&", "&amp;").replaceAll('"', "&quot;").replaceAll("<", "&lt;");

/** `plotgres` is the address of Plotgres, which can have a path. The token is after the #, so that it reaches neither the log of a proxy nor another site. */
export const linkAddress = (plotgres: string, token: string) => `${plotgres}/shared#${token}`;

const frameAddress = (plotgres: string, token: string, theme: EmbedTheme) =>
  `${plotgres}/embed${theme === "system" ? "" : `?theme=${theme}`}#${token}`;

/**
 * What to put into a page of another site. The script gives the frame the height of its content.
 * docs/sharing.md explains it. Browsers name only the origin of a message, without a path.
 */
export const embedCode = (
  plotgres: string,
  token: string,
  title: string,
  theme: EmbedTheme,
): string => `<iframe src="${escape(frameAddress(plotgres, token, theme))}" title="${escape(title)}" width="100%" height="600" style="border: 0"></iframe>
<script>
  addEventListener("message", ({ origin, source, data }) => {
    if (origin !== ${JSON.stringify(new URL(plotgres).origin)} || data?.type !== "plotgres:height") return;
    for (const frame of document.querySelectorAll("iframe")) {
      if (frame.contentWindow === source) frame.style.height = \`\${data.height}px\`;
    }
  });
</script>`;
