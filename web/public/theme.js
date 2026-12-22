// Runs before the first paint, so that a chosen theme does not flash the other
// one. It is a file because the content security policy forbids inline scripts.
try {
  const theme = localStorage.getItem("plotgres.theme");
  if (theme === "light" || theme === "dark") {
    document.documentElement.dataset.theme = theme;
  }
} catch {
  // Storage is blocked: follow the system.
}
