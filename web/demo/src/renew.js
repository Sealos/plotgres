/*
 * GitHub Pages lets browsers keep a page for ten minutes, but has no files of an older demo.
 * So a page can miss its own files: at once, or later, when a part of the app is opened or a
 * database starts again. This then loads the new page. It has a name that never changes and
 * runs first, because even the script of the page can be missing.
 */
const address = new URL(".", /** @type {HTMLScriptElement} */ (document.currentScript).src);
/* No filter of a dashboard can have a name with a hyphen, and they are in the address too. */
const openName = "demo-open";
const renewedName = "demo-renewed";
/** This page is the new one already. Until the next update it is not loaded again, whatever is missing. */
const isRenewed = new URLSearchParams(window.location.search).has(renewedName);
/** How long that is, in milliseconds since the page was opened. */
const settled = 600_000;

/** @type {Promise<boolean> | undefined} */
let renewing;

/** Loads the page again if the website has a newer one, and says whether it does. */
window.renewDemo = () =>
  (renewing ??= renew()
    .catch(() => false)
    .finally(() => {
      // The website may have a newer one the next time, or somebody stayed because of unsaved work.
      renewing = undefined;
    }));

async function renew() {
  const script = document.querySelector("script[type=module]")?.getAttribute("src");
  if ((isRenewed && performance.now() < settled) || script == null) {
    return false;
  }
  const answer = await fetch(address, { cache: "reload", signal: AbortSignal.timeout(10_000) });
  if (!answer.ok || (await answer.text()).includes(script)) {
    return false; // Something else is wrong. The names of all files depend on their content.
  }
  const { pathname, search, hash } = window.location;
  const target = new URL(address);
  // As 404.html of the website does it. The time makes it an address that no cache knows.
  target.searchParams.set(
    openName,
    new URLSearchParams(search).get(openName) ?? pathname.slice(address.pathname.length) + search,
  );
  target.searchParams.set(renewedName, String(Date.now()));
  target.hash = hash;
  window.location.replace(target);
  return true;
}

// A part of the app, which Vite reports.
window.addEventListener("vite:preloadError", () => {
  void window.renewDemo?.();
});

// The script of the page or its styles. These errors do not bubble.
window.addEventListener(
  "error",
  ({ target }) => {
    if (!(target instanceof HTMLScriptElement || target instanceof HTMLLinkElement)) {
      return;
    }
    void window.renewDemo?.().then((renews) => {
      const text = document.getElementById("demo-text");
      if (!renews && target instanceof HTMLScriptElement && target.type === "module" && text !== null) {
        text.textContent = "The demo could not be loaded. Reload the page to try again.";
        document.getElementById("demo-progress")?.remove();
        document.getElementById("demo-preview")?.remove();
      }
    });
  },
  true,
);
