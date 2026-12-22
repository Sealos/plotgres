import { cleanup, configure } from "@testing-library/react";
import { afterEach } from "vitest";

// Parts that load on first use can take more than the default of a second on a busy machine.
configure({ asyncUtilTimeout: 4000 });

/*
 * What components use and jsdom lacks. These are only the parts that tests need:
 * the focus handling and the top layer of real browsers are not imitated.
 */
class TestResizeObserver implements ResizeObserver {
  readonly #callback: ResizeObserverCallback;
  constructor(callback: ResizeObserverCallback) {
    this.#callback = callback;
  }
  observe(target: Element) {
    const { offsetWidth, offsetHeight } = target as HTMLElement;
    const size = [{ inlineSize: offsetWidth, blockSize: offsetHeight }];
    this.#callback(
      [
        {
          target,
          contentRect: target.getBoundingClientRect(),
          borderBoxSize: size,
          contentBoxSize: size,
          devicePixelContentBoxSize: size,
        },
      ],
      this,
    );
  }
  unobserve() {
    // Sizes never change here.
  }
  disconnect() {
    // Sizes never change here.
  }
}
globalThis.ResizeObserver = TestResizeObserver;

HTMLDialogElement.prototype.showModal = function () {
  this.setAttribute("open", "");
};
HTMLDialogElement.prototype.close = function () {
  if (this.hasAttribute("open")) {
    this.removeAttribute("open");
    this.dispatchEvent(new Event("close"));
  }
};

const openPopovers = new WeakSet<HTMLElement>();
HTMLElement.prototype.togglePopover = function (this: HTMLElement, options) {
  const wasOpen = openPopovers.has(this);
  const open = typeof options === "boolean" ? options : !wasOpen;
  if (open !== wasOpen) {
    // Browsers take the focus from what they hide.
    if (!open && this.contains(document.activeElement)) {
      (document.activeElement as HTMLElement).blur();
    }
    openPopovers[open ? "add" : "delete"](this);
    // The default style sheet of jsdom hides every popover.
    this.style.display = open ? "block" : "";
    this.dispatchEvent(Object.assign(new Event("toggle"), { newState: open ? "open" : "closed" }));
  }
  return open;
};
document.addEventListener("click", (event) => {
  const button = (event.target as Element).closest("[popovertarget]");
  if (button !== null) {
    document.getElementById(button.getAttribute("popovertarget") ?? "")?.togglePopover();
  }
});

Element.prototype.scrollTo = function (this: Element, options?: ScrollToOptions | number) {
  if (typeof options === "object") {
    this.scrollTop = options.top ?? this.scrollTop;
    this.scrollLeft = options.left ?? this.scrollLeft;
    this.dispatchEvent(new Event("scroll"));
  }
};

window.scrollTo = () => {
  // Nothing has a position here.
};

// The editor measures its text.
Range.prototype.getClientRects = () => document.createElement("div").getClientRects();

Element.prototype.scrollIntoView = () => {
  // Nothing has a position here.
};

afterEach(cleanup);
