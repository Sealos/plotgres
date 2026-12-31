// Runs before the first paint, so that a chosen theme does not flash the other
// one. It is a file because the content security policy forbids inline scripts.
try {
  // Below which path Plotgres is. The names are those of src/address.ts.
  const { path = "" } = document.documentElement.dataset;
  const names = path === "" ? "plotgres." : `plotgres:${path}:`;
  const theme = localStorage.getItem(`${names}theme`);
  if (theme === "light" || theme === "dark") {
    document.documentElement.dataset.theme = theme;
  }
  // The colours of whoever is signed in, see src/theme/colors.ts. Pages for people who are not have the usual ones.
  /** @type {unknown} */
  const kept = JSON.parse(localStorage.getItem(`${names}colors`) ?? "{}");
  if (!/^\/(status|choose-password|forgot-password|sign-in)(\/|$)/.test(location.pathname.slice(path.length))) {
    for (const [name, value] of Object.entries(/** @type {Record<string, string>} */ (kept))) {
      if (
        /^--color-[a-z-]+$/.test(name) &&
        /^light-dark\((#[0-9a-f]{6}|transparent), (#[0-9a-f]{6}|transparent)\)$/.test(value)
      ) {
        document.documentElement.style.setProperty(name, value);
      }
    }
  }
} catch {
  // Storage is blocked, or has something else: follow the system, with the usual colours.
}
