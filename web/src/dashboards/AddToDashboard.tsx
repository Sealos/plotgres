import { type SyntheticEvent, useState } from "react";

import type { ApiClient } from "../api/client";
import { describeError, toApiError } from "../api/failures";
import type { Dashboard, Named, Question } from "../api/types";
import { nameOfFolder, personalFolder } from "../app/folders";
import { LinkButton } from "../app/LinkButton";
import { useDashboards, useFolders, useLibrary } from "../app/library";
import { useMove } from "../app/moving";
import { useSearched } from "../app/pages";
import { ResourceView } from "../app/ResourceView";
import { SearchField } from "../app/SearchField";
import { useSession } from "../session/session";
import { Badge, Button, Dialog, TextField } from "../ui";
import styles from "./AddQuestionDialog.module.css";
import { newQuestionCard, toDashboardInput, toEdited } from "./cards";
import { freePlace } from "./layout";
import { cardsOn } from "./tabs";

/** The size of a new card, in columns and rows of the grid. */
const [width, height] = [6, 5];

/** Puts a question at the end of a saved dashboard, on its first tab if it has some, and leaves everything else there as it is. */
async function append(api: ApiClient, dashboardId: string, question: Question, isAgain = false): Promise<Dashboard> {
  const {
    name,
    description,
    refresh_seconds,
    hide_events = false,
    cards,
    tabs = [],
    version,
  } = await api.request<Dashboard>(`/api/dashboards/${dashboardId}`);
  const card = newQuestionCard("new", question, freePlace(cardsOn(cards, tabs[0]?.id), width, height));
  try {
    return await api.request<Dashboard>(`/api/dashboards/${dashboardId}`, {
      method: "PUT",
      body: toDashboardInput(
        { name, description, refresh_seconds, hide_events },
        [...cards.map(toEdited), card],
        version,
      ),
    });
  } catch (error) {
    // Somebody saved it in this moment. The new version has room at its end too.
    if (!isAgain && toApiError(error).code === "version_conflict") {
      return append(api, dashboardId, question, true);
    }
    throw error;
  }
}

interface AddToDashboardProps {
  open: boolean;
  question: Named & { folder_id: string };
  /** Whether the page has changes that are not saved. */
  isChanged?: boolean;
  onClose: () => void;
  /** Called when the question was moved, so that others see it on the dashboard. */
  onMoved: () => void;
}

/** Puts a saved question on a dashboard, from its own page. */
export const AddToDashboard = ({ open, onClose, ...props }: AddToDashboardProps) => (
  <Dialog open={open} title="Add to a dashboard" onClose={onClose}>
    <Dashboards {...props} onClose={onClose} />
  </Dialog>
);

const newOne = "new";

function Dashboards({ question, isChanged = false, onClose, onMoved }: Omit<AddToDashboardProps, "open">) {
  const { api } = useSession();
  const dashboards = useDashboards();
  const library = useLibrary();
  const { folders } = useFolders();
  const move = useMove();
  const [search, setSearch] = useState("");
  const { items: found = [], onMore, loading, error: missing } = useSearched("dashboards", search);
  const [chosen, setChosen] = useState<string>();
  /** The folder of the chosen dashboard, which a search can take off the list. */
  const [folder, setFolder] = useState<string>();
  const [name, setName] = useState("");
  const [pending, setPending] = useState(false);
  const [problem, setProblem] = useState("");
  const [done, setDone] = useState<Dashboard>();
  /** The folder of a dashboard that others see, for a question that only this person sees. */
  const [asking, setAsking] = useState<string>();

  async function add(shareIn?: string) {
    setPending(true);
    setProblem("");
    try {
      if (shareIn !== undefined) {
        await move([{ kind: "question", id: question.id }], shareIn);
        onMoved();
      }
      const whole = await api.request<Question>(`/api/questions/${question.id}`);
      const saved =
        chosen === newOne
          ? await api.request<Dashboard>("/api/dashboards", {
              method: "POST",
              body: {
                name: name.trim(),
                description: "",
                refresh_seconds: null,
                folder_id: whole.folder_id,
                cards: [{ kind: "question", question_id: whole.id, title: "", x: 0, y: 0, width, height }],
              },
            })
          : await append(api, chosen ?? "", whole);
      library?.dashboards.reload();
      setDone(saved);
    } catch (error) {
      setProblem(`The question was not added. ${describeError(error)}`);
    }
    setPending(false);
  }

  if (done !== undefined) {
    return (
      <div className={styles.picker}>
        <p role="status">
          <strong>{question.name}</strong> is on the dashboard <strong>{done.name}</strong> now
          {done.tabs?.[0] !== undefined && (
            <>
              , on the tab <strong>{done.tabs[0].name}</strong>
            </>
          )}
          .
        </p>
        <div>
          <LinkButton to={`/dashboards/${done.id}`} variant="primary">
            Open the dashboard
          </LinkButton>{" "}
          <Button variant="quiet" data-autofocus onClick={onClose}>
            Stay here
          </Button>
        </div>
      </div>
    );
  }
  if (asking !== undefined) {
    return (
      <div className={styles.picker}>
        <p>
          <strong>{question.name}</strong> is in your personal folder, and others can see this dashboard. Move the
          question to {nameOfFolder(folders, asking)}, so that they can see it too?
        </p>
        <div role="alert" className={styles.problem}>
          {problem !== "" && <p>{problem}</p>}
        </div>
        <div>
          <Button
            variant="primary"
            data-autofocus
            pending={pending}
            onClick={() => {
              void add(asking);
            }}
          >
            Share and add it
          </Button>{" "}
          <Button
            variant="quiet"
            onClick={() => {
              setAsking(undefined);
              setProblem("");
            }}
          >
            Back
          </Button>
        </div>
      </div>
    );
  }
  return (
    <ResourceView resource={dashboards} loading="Loading the dashboards" failed="The dashboards could not be loaded">
      {({ dashboards: all }) => {
        const submit = (event: SyntheticEvent) => {
          event.preventDefault();
          if (chosen === undefined || pending) {
            setProblem(chosen === undefined ? "Choose a dashboard." : "");
          } else if (chosen === newOne && name.trim() === "") {
            setProblem("Give the new dashboard a name.");
          } else if (folder !== undefined && folder !== personalFolder && question.folder_id === personalFolder) {
            setAsking(folder);
          } else {
            void add();
          }
        };
        const choice = (id: string, label: string, within?: string) => (
          <li key={id}>
            <label>
              <input
                type="radio"
                name="dashboard"
                value={id}
                checked={chosen === id}
                onChange={() => {
                  setChosen(id);
                  setFolder(within);
                  setProblem("");
                }}
              />
              <span className={styles.name}>{label}</span>
              {within === personalFolder && <Badge>Private</Badge>}
            </label>
          </li>
        );
        return (
          <form className={styles.picker} onSubmit={submit}>
            {isChanged && <p>The dashboard shows the question as it was saved, without your changes on this page.</p>}
            {all.length > 0 && <SearchField label="Search dashboards" value={search} onChange={setSearch} autoFocus />}
            <ul className={styles.list} aria-label="Dashboards">
              {choice(newOne, "New dashboard")}
              {found.map((dashboard) => choice(dashboard.id, dashboard.name, dashboard.folder_id))}
              {onMore !== undefined && (
                <li>
                  <Button variant="quiet" pending={loading} onClick={onMore}>
                    Load more
                  </Button>
                </li>
              )}
            </ul>
            {missing !== undefined && <p>{`The dashboards could not be loaded. ${missing.message}`}</p>}
            {chosen === newOne && (
              <TextField
                name="name"
                label="Name of the new dashboard"
                autoComplete="off"
                maxLength={200}
                value={name}
                onChange={(event) => {
                  setName(event.target.value);
                }}
              />
            )}
            <div role="alert" className={styles.problem}>
              {problem !== "" && <p>{problem}</p>}
            </div>
            <div>
              <Button type="submit" variant="primary" pending={pending}>
                Add
              </Button>{" "}
              <Button variant="quiet" onClick={onClose}>
                Cancel
              </Button>
            </div>
          </form>
        );
      }}
    </ResourceView>
  );
}
