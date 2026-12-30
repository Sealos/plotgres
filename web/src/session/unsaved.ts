/*
 * The pages that have changes which only exist on the screen. Leaving such a page asks
 * first, and so does signing out, which cannot be noticed by the page itself.
 */
const pages = new Set<symbol>();

/** Returns what to call once the changes are saved or given up. */
export function addUnsavedPage(): () => void {
  const page = Symbol("page with unsaved changes");
  pages.add(page);
  return () => {
    pages.delete(page);
  };
}

export const hasUnsavedPage = () => pages.size > 0;
