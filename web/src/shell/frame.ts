import { createContext, use, useLayoutEffect } from "react";

/**
 * The places of the shell that belong to the page: the line of tabs above it, which is its
 * title and holds its buttons, and the column beside it.
 */
export interface Frame {
  /** Before the tabs. */
  start: HTMLElement | null;
  /** After the tabs. */
  end: HTMLElement | null;
  /** The column beside a workspace. */
  side: HTMLElement | null;
  /** What the open page calls itself, which is newer than the list. */
  title: string | undefined;
  setTitle: (title: string | undefined) => void;
}

/** Without a frame, as in tests of one page, pages show their title and buttons themselves. */
export const FrameContext = createContext<Frame | undefined>(undefined);

export function useFrame(title?: string): Frame | undefined {
  const frame = use(FrameContext);
  const setTitle = frame?.setTitle;
  // Before it is painted, or the tab would have the name of the page before for a moment.
  useLayoutEffect(() => {
    if (title === undefined || setTitle === undefined) {
      return undefined;
    }
    setTitle(title);
    return () => {
      setTitle(undefined);
    };
  }, [title, setTitle]);
  return frame;
}
