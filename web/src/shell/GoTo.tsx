import { type KeyboardEvent, useId, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router";

import { nameOfFolder, topFolder } from "../app/folders";
import { iconOf, isQuestion, type LibraryItem, pathOfItem, useFolders } from "../app/library";
import { useFirst, useNamed, usePages } from "../app/pages";
import { readRecent, recentKey } from "../app/recent";
import { fit, matches } from "../app/search";
import { useFound } from "../app/useFound";
import { Dialog, Icon, type IconName } from "../ui";
import type { CreateAction } from "./AppShell";
import styles from "./GoTo.module.css";
import { type NavigationItem } from "./navigation";

interface GoToProps {
  open: boolean;
  onClose: () => void;
  userId: string;
  create: readonly CreateAction[];
  pages: readonly NavigationItem[];
}

/** "Dashboard" becomes "dashboard", and "SQL query" stays as it is. */
const inSentence = (label: string) =>
  /^[A-Z]{2}/.test(label) ? label : `${label.charAt(0).toLowerCase()}${label.slice(1)}`;

/** Finds everything that can be opened or created, by its name. */
export function GoTo({ open, onClose, ...props }: GoToProps) {
  return (
    <Dialog bare open={open} title="Go to" onClose={onClose}>
      <Finder {...props} onClose={onClose} />
    </Dialog>
  );
}

const mostShown = 60;

const keyOf = (item: LibraryItem) => recentKey(isQuestion(item) ? "questions" : "dashboards", item.id);

interface Choice {
  key: string;
  icon: IconName;
  name: string;
  detail: string;
  tags?: readonly string[];
  onChoose: () => void;
}

function Finder({ onClose, userId, create, pages }: Omit<GoToProps, "open">) {
  const id = useId();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const [text, setText] = useState("");
  const [active, setActive] = useState(0);
  const dashboards = useFirst("dashboards");
  const questions = useFirst("questions");
  const isComplete = dashboards.isComplete && questions.isComplete;
  const byServer = useFound(isComplete ? text : "");
  // What is not loaded is found by the server, a moment later than the rest.
  const { items: others, loading } = usePages(
    isComplete || text.trim() === "" ? undefined : { search: text, order: "fit", limit: mostShown },
  );
  const list = useRef<HTMLUListElement>(null);
  const [recent] = useState(() => readRecent(userId));
  const to = (path: string) => () => {
    void navigate(path);
  };

  const place = ({ key }: Choice) => recent.indexOf(key);
  const { folders } = useFolders();
  const named = useNamed(recent);
  /** With its folder, unless that is the one at the top. */
  const placed = (detail: string, { folder_id }: LibraryItem) => {
    const folder = folder_id === topFolder ? "" : nameOfFolder(folders, folder_id);
    return folder === "" ? detail : `${detail} in ${folder}`;
  };
  const items = [
    ...new Map(
      [
        ...(dashboards.items ?? []),
        ...(questions.items ?? []),
        ...recent.flatMap((key) => named(key) ?? []),
        ...(others ?? []),
      ].map((item) => [keyOf(item), item]),
    ).values(),
  ];
  const foundThere = new Set(others?.map(keyOf));
  const found: readonly Choice[] = [
    ...items.map((item): Choice => ({
      key: keyOf(item),
      icon: iconOf(item),
      name: item.name,
      detail: placed(isQuestion(item) ? `Question on ${item.connection.name}` : "Dashboard", item),
      tags: item.tags,
      onChoose: to(pathOfItem(item)),
    })),
    ...folders
      .filter(({ id }) => id !== topFolder)
      .map(({ id }): Choice => ({
        key: `folder ${id}`,
        icon: "folder",
        name: nameOfFolder(folders, id),
        detail: "Folder",
        onChoose: to(`/library?folder=${id}`),
      })),
    ...create.map(({ label, onSelect }): Choice => ({
      key: `create ${label}`,
      icon: "plus",
      name: `New ${inSentence(label)}`,
      detail: "Create",
      onChoose: onSelect,
    })),
    ...pages.map(({ label, path, icon, tags }): Choice => ({
      key: path,
      icon,
      name: label,
      detail: "Page",
      tags: tags ?? [],
      onChoose: to(path),
    })),
  ].filter(
    ({ key, name, detail, tags = [] }) =>
      matches(text, name, detail, ...tags) || byServer.has(key.replace(/^\w+\//, "")) || foundThere.has(key),
  );
  /** What was opened last comes first, also among what fits the text. Without this page, so that Enter goes back to the one before. */
  const opened = found
    .filter((choice) => place(choice) >= 0 && `/${choice.key}` !== pathname)
    .sort((a, b) => place(a) - place(b))
    .slice(0, text === "" ? 5 : mostShown);
  const rest = found.filter((choice) => !opened.includes(choice)).sort((a, b) => fit(text, a.name) - fit(text, b.name));
  const choices = [...opened, ...rest].slice(0, mostShown);
  const at = Math.min(active, choices.length - 1);

  const choose = (choice: Choice | undefined) => {
    if (choice !== undefined) {
      onClose();
      choice.onChoose();
    }
  };
  function onKeyDown(event: KeyboardEvent) {
    const next = { ArrowDown: (at + 1) % choices.length, ArrowUp: at <= 0 ? choices.length - 1 : at - 1 }[event.key];
    if (next !== undefined && choices.length > 0) {
      event.preventDefault();
      setActive(next);
      list.current?.children[next]?.scrollIntoView({ block: "nearest" });
    } else if (event.key === "Enter") {
      event.preventDefault();
      choose(choices[at]);
    }
  }

  return (
    <div>
      <label className={styles.search}>
        <Icon name="search" />
        <span className="visually-hidden">Go to</span>
        <input
          type="text"
          role="combobox"
          aria-expanded="true"
          aria-controls={`${id}-list`}
          aria-activedescendant={choices.length > 0 ? `${id}-${String(at)}` : undefined}
          placeholder="Find a dashboard, a question or a page"
          autoComplete="off"
          spellCheck={false}
          data-autofocus
          value={text}
          onKeyDown={onKeyDown}
          onChange={(event) => {
            setText(event.target.value);
            setActive(0);
          }}
        />
      </label>
      {choices.length === 0 && <p className={styles.none}>{loading ? "Searching" : "Nothing matches."}</p>}
      <ul ref={list} id={`${id}-list`} role="listbox" aria-label="Found" className={styles.list}>
        {choices.map((choice, index) => (
          <li
            key={choice.key}
            id={`${id}-${String(index)}`}
            role="option"
            aria-selected={index === at}
            className={styles.option}
            data-group={
              text !== "" || opened.length === 0
                ? undefined
                : index === 0
                  ? "Opened last"
                  : index === opened.length
                    ? "Everything"
                    : undefined
            }
            onPointerMove={() => {
              setActive(index);
            }}
            onClick={() => {
              choose(choice);
            }}
          >
            <Icon name={choice.icon} />
            <span className={styles.name}>{choice.name}</span>
            <span className={styles.detail}>{choice.detail}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}
