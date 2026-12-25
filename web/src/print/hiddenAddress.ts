/**
 * Browsers can print the address of the page at the edge of the paper. That of a public link opens the dashboard for whoever
 * reads it, so its secret part, which follows #, is not there while the browser prints.
 */
export function createHiddenAddress() {
  let hidden: string | undefined;
  return {
    hide: () => {
      if (hidden === undefined && window.location.hash !== "") {
        hidden = window.location.href;
        window.history.replaceState(window.history.state, "", window.location.pathname + window.location.search);
      }
    },
    restore: () => {
      // Unless the page went on to another one meanwhile.
      if (hidden !== undefined && window.location.hash === "") {
        window.history.replaceState(window.history.state, "", hidden);
      }
      hidden = undefined;
    },
  };
}
