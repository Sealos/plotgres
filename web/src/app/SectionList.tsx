import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";

import { Button, Menu, MenuItem, useVeryWide } from "../ui";
import { type Section, SectionsContext } from "./sectionsContext";
import styles from "./SectionList.module.css";

/** In the order of the page, whichever of them was loaded first. */
const inOrder = (sections: readonly Section[]) =>
  sections
    .map((section) => ({ section, element: document.getElementById(section.id) }))
    .sort((a, b) =>
      a.element === null || b.element === null
        ? 0
        : a.element.compareDocumentPosition(b.element) & Node.DOCUMENT_POSITION_FOLLOWING
          ? -1
          : 1,
    )
    .map(({ section }) => section);

/** The keyboard and screen readers go on from there. */
function goTo(id: string) {
  const element = document.getElementById(id);
  element?.focus({ preventScroll: true });
  element?.scrollIntoView();
}

/** A long page, with a list of its sections that leads to them: beside it, or above it in a narrow window. */
export function SectionList({ children }: { children: ReactNode }) {
  const [sections, setSections] = useState<readonly Section[]>([]);
  const add = useCallback((section: Section) => {
    setSections((known) => inOrder([...known, section]));
    return () => {
      setSections((known) => known.filter((other) => other !== section));
    };
  }, []);
  const veryWide = useVeryWide();
  const navigate = useNavigate();
  const { hash } = useLocation();

  // The sections arrive one after the other and move each other down, so an address with one of them is
  // followed again each time, until somebody does something.
  const wanted = useRef(hash.slice(1));
  useEffect(() => {
    const stop = () => {
      wanted.current = "";
    };
    const events = ["wheel", "pointerdown", "keydown"] as const;
    for (const event of events) {
      window.addEventListener(event, stop, { passive: true });
    }
    return () => {
      for (const event of events) {
        window.removeEventListener(event, stop);
      }
    };
  }, []);
  useEffect(() => {
    if (wanted.current !== "" && sections.some(({ id }) => id === wanted.current)) {
      goTo(wanted.current);
    }
  }, [sections]);

  return (
    <div className={styles.page}>
      {veryWide ? (
        <nav aria-label="On this page" className={styles.side}>
          <h2>On this page</h2>
          <ul>
            {sections.map(({ id, title }) => (
              <li key={id}>
                <Link
                  to={`#${id}`}
                  preventScrollReset
                  onClick={(event) => {
                    // With one of these keys, the browser opens it elsewhere.
                    if (!event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey) {
                      goTo(id);
                    }
                  }}
                >
                  {title}
                </Link>
              </li>
            ))}
          </ul>
        </nav>
      ) : (
        <div className={styles.above}>
          <Menu
            label="On this page"
            trigger={(props) => (
              <Button {...props} icon="list">
                On this page
              </Button>
            )}
          >
            {sections.map(({ id, title }) => (
              <MenuItem
                key={id}
                onSelect={() => {
                  void navigate(`#${id}`, { preventScrollReset: true });
                  goTo(id);
                }}
              >
                {title}
              </MenuItem>
            ))}
          </Menu>
        </div>
      )}
      <div className={styles.sections}>
        <SectionsContext value={add}>{children}</SectionsContext>
      </div>
    </div>
  );
}
