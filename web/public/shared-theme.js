// The page of a public link follows its address, such as /embed?theme=dark, and otherwise the
// system. It runs before the first paint. What somebody chose in Plotgres does not count here.
{
  const theme = new URLSearchParams(location.search).get("theme");
  if (theme === "light" || theme === "dark") {
    document.documentElement.dataset.theme = theme;
    document.querySelector('meta[name="color-scheme"]')?.setAttribute("content", theme);
  }
}
