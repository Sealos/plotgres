import { createContext, type MouseEvent, type ReactNode, use } from "react";

import { pageAddress } from "../address";

/** How the app goes to another page of its own. The page for visitors has none of them. */
export interface InnerLinks {
  hrefOf: (path: string) => string;
  go: (path: string) => void;
}

export const InnerLinksContext = createContext<InnerLinks | undefined>(undefined);

/** A link of a cell. Another site opens in a tab of its own, and learns nothing about this page. */
export function CellLink({
  address,
  className,
  tabIndex,
  children,
}: {
  address: string;
  className?: string | undefined;
  tabIndex?: number;
  children: ReactNode;
}) {
  const inner = use(InnerLinksContext);
  // It would be dragged in place of selecting cells.
  const common = { className, tabIndex, draggable: false };
  if (!address.startsWith("/")) {
    return (
      <a {...common} href={address} target="_blank" rel="noopener noreferrer">
        {children}
      </a>
    );
  }
  return (
    <a
      {...common}
      href={(inner?.hrefOf ?? pageAddress)(address)}
      onClick={(event: MouseEvent) => {
        // Everything else opens a tab or a window.
        if (
          inner !== undefined &&
          event.button === 0 &&
          !event.metaKey &&
          !event.ctrlKey &&
          !event.shiftKey &&
          !event.altKey
        ) {
          event.preventDefault();
          inner.go(address);
        }
      }}
    >
      {children}
    </a>
  );
}
