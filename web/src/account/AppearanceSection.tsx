import { type ReactNode, useEffect, useEffectEvent, useRef, useState } from "react";
import { flushSync } from "react-dom";

import { describeError, toApiError } from "../api/failures";
import type { ChosenTheme, OwnTheme, OwnThemes } from "../api/types";
import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { saveFile } from "../app/saveFile";
import { copyText } from "../results/clipboard";
import { useSession } from "../session/session";
import { canChangeColors, themeOf } from "../theme/colors";
import { writeDocument } from "../theme/document";
import { setTheme, type ThemeChoice, themeChoices, useThemeChoice } from "../theme/theme";
import { readyThemes, type Theme } from "../theme/themes";
import { ThemeThumbnail } from "../theme/ThemePreview";
import { Button, ConfirmDialog, Icon, IconButton, Menu, MenuItem, Select, useToast } from "../ui";
import styles from "./Appearance.module.css";
import { ImportTheme } from "./ImportTheme";
import { type Draft, ThemeEditor } from "./ThemeEditor";

const path = "/api/account/themes";

/** The colours that a person sees. Everybody chooses their own. */
export function AppearanceSection() {
  const themes = useResource<OwnThemes>(path);
  const choice = useThemeChoice();
  const section = useRef<HTMLElement>(null);
  return (
    <PageSection
      ref={section}
      id="appearance"
      title="Appearance"
      description="Only you see this, in every browser you sign in with. Charts, warnings and public links look the same for everyone."
    >
      <Select
        name="mode"
        label="Light or dark"
        hint="In this browser."
        options={themeChoices}
        value={choice}
        onChange={({ target }) => {
          setTheme(target.value as ThemeChoice);
        }}
      />
      <ResourceView resource={themes} loading="Loading your themes" failed="Your themes could not be loaded">
        {(data) => (
          <Themes
            data={data}
            onChanged={themes.replace}
            onOutdated={themes.reload}
            focusSection={() => {
              section.current?.focus();
            }}
          />
        )}
      </ResourceView>
    </PageSection>
  );
}

interface ThemesProps {
  data: OwnThemes;
  onChanged: (after: OwnThemes) => void;
  onOutdated: () => void;
  focusSection: () => void;
}

function Themes({ data: { chosen: listed, themes, most }, onChanged, onOutdated, focusSection }: ThemesProps) {
  const { api, user, userChanged } = useSession();
  // What the page has now. It can have been chosen in another tab or browser, and be a theme that is not in the list yet.
  const chosen = user.theme ?? listed;
  const isOutdated = JSON.stringify(chosen) !== JSON.stringify(listed);
  const reload = useEffectEvent(onOutdated);
  useEffect(() => {
    if (isOutdated) {
      reload();
    }
  }, [isOutdated]);
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [draft, setDraft] = useState<Draft>();
  const [importing, setImporting] = useState(false);
  const [deleting, setDeleting] = useState<OwnTheme>();
  const [failure, setFailure] = useState<string>();
  const isFull = themes.length >= most;

  const accept = (after: OwnThemes) => {
    onChanged(after);
    userChanged({ ...user, theme: after.chosen });
  };
  /** Shows an answer and closes the dialog. What opened that can be gone by now, and the focus with it. */
  const finish = (after: OwnThemes, close: () => void) => {
    flushSync(() => {
      close();
      accept(after);
    });
    if (document.activeElement === null || document.activeElement === document.body) {
      focusSection();
    }
  };
  const refused = (error: unknown) => {
    if (toApiError(error).status === 404) {
      onOutdated(); // Deleted in another tab.
    }
    return describeError(error);
  };
  const choose = async (body: { ready: string } | { id: string }) => {
    setPending(true);
    try {
      accept(await api.request<OwnThemes>(`${path}/chosen`, { method: "PUT", body }));
    } catch (error) {
      toast("error", refused(error));
    }
    setPending(false);
  };
  const remove = async ({ id, name }: OwnTheme) => {
    setPending(true);
    try {
      const after = await api.request<OwnThemes>(`${path}/${id}`, { method: "DELETE" });
      finish(after, () => {
        setDeleting(undefined);
      });
      toast("success", `${name} was deleted.`);
    } catch (error) {
      setFailure(refused(error));
    }
    setPending(false);
  };
  const copy = async (theme: Theme) => {
    try {
      await copyText(writeDocument(theme));
      toast("success", `${theme.name} was copied as JSON.`);
    } catch {
      toast("error", "The browser refused to copy. Save the theme as a file instead.");
    }
  };
  const save = (theme: Theme) => {
    saveFile(new Blob([writeDocument(theme)], { type: "application/json" }), fileName(theme.name));
  };
  const startFrom = (theme: Theme) => {
    setDraft({ title: "New theme", theme: { ...theme, name: "" } });
  };
  const share = (theme: Theme) => (
    <>
      <MenuItem
        icon="copy"
        onSelect={() => {
          void copy(theme);
        }}
      >
        Copy as JSON
      </MenuItem>
      <MenuItem
        icon="download"
        onSelect={() => {
          save(theme);
        }}
      >
        Save as file
      </MenuItem>
    </>
  );

  return (
    <>
      {!canChangeColors() && <p>This browser is too old for other colours, so it shows Butter.</p>}
      <ul aria-label="Themes" className={styles.themes}>
        {Object.entries(readyThemes).map(([ready, theme]) => (
          <ThemeCard
            key={ready}
            theme={theme}
            isChosen={isReady(chosen, ready)}
            pending={pending}
            onChoose={() => {
              void choose({ ready });
            }}
          >
            {!isFull && (
              <MenuItem
                icon="plus"
                onSelect={() => {
                  startFrom(theme);
                }}
              >
                New theme from this
              </MenuItem>
            )}
            {share(theme)}
          </ThemeCard>
        ))}
        {themes.map((theme) => (
          <ThemeCard
            key={theme.id}
            theme={theme}
            isChosen={chosen.own?.id === theme.id}
            pending={pending}
            onChoose={() => {
              void choose({ id: theme.id });
            }}
          >
            <MenuItem
              icon="format"
              onSelect={() => {
                setDraft({ title: `Change ${theme.name}`, id: theme.id, theme });
              }}
            >
              Change
            </MenuItem>
            {share(theme)}
            <MenuItem
              danger
              onSelect={() => {
                setFailure(undefined);
                setDeleting(theme);
              }}
            >
              Delete
            </MenuItem>
          </ThemeCard>
        ))}
      </ul>
      {isFull ? (
        <p>You have {most} themes of your own, which is the most. Delete one to make another.</p>
      ) : (
        <div className={styles.actions}>
          <Button
            icon="plus"
            onClick={() => {
              startFrom(themeOf(chosen));
            }}
          >
            New theme
          </Button>
          <Button
            onClick={() => {
              setImporting(true);
            }}
          >
            Import
          </Button>
        </div>
      )}
      {importing && (
        <ImportTheme
          onClose={() => {
            setImporting(false);
          }}
          onRead={(theme) => {
            setImporting(false);
            setDraft({ title: "Import a theme", theme });
          }}
        />
      )}
      {draft !== undefined && (
        <ThemeEditor
          draft={draft}
          onClose={() => {
            setDraft(undefined);
          }}
          onSaved={(after, name) => {
            finish(after, () => {
              setDraft(undefined);
            });
            toast("success", `${name} was saved.`);
          }}
        />
      )}
      <ConfirmDialog
        open={deleting !== undefined}
        danger
        title={`Delete ${deleting?.name ?? ""}?`}
        confirmLabel="Delete theme"
        pending={pending}
        error={failure}
        onCancel={() => {
          setDeleting(undefined);
        }}
        onConfirm={() => {
          if (deleting !== undefined) {
            void remove(deleting);
          }
        }}
      >
        {deleting !== undefined && chosen.own?.id === deleting.id ? "You use it now, and go back to Butter. " : ""}
        This cannot be undone. You can save it as a file first.
      </ConfirmDialog>
    </>
  );
}

/** A name that this version does not know looks like the default, see themeOf. */
const isReady = (chosen: ChosenTheme, ready: string) =>
  chosen.own === undefined && themeOf(chosen) === readyThemes[ready as keyof typeof readyThemes];

/** Letters and digits only, whatever the theme is called. */
function fileName(name: string): string {
  const plain = name
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, "-")
    .replace(/^-|-$/g, "");
  return `${plain === "" ? "theme" : plain}.plotgres-theme.json`;
}

interface ThemeCardProps {
  theme: Theme;
  isChosen: boolean;
  pending: boolean;
  onChoose: () => void;
  /** What else can be done with it, for its menu. */
  children: ReactNode;
}

function ThemeCard({ theme, isChosen, pending, onChoose, children }: ThemeCardProps) {
  return (
    <li className={styles.theme}>
      <button
        type="button"
        aria-pressed={isChosen}
        aria-disabled={pending}
        className={styles.choice}
        onClick={() => {
          if (!pending && !isChosen) {
            onChoose();
          }
        }}
      >
        <ThemeThumbnail theme={theme} />
        <span className={styles.name}>
          <span className={styles.slot}>{isChosen && <Icon name="check" />}</span>
          <span>{theme.name}</span>
        </span>
      </button>
      <div className={styles.more}>
        <Menu
          label={theme.name}
          trigger={(props) => <IconButton {...props} icon="more" label={`More about ${theme.name}`} />}
        >
          {children}
        </Menu>
      </div>
    </li>
  );
}
