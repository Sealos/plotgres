import { useState } from "react";

import { toFormErrors } from "../api/failures";
import type { OwnThemes } from "../api/types";
import { useSession } from "../session/session";
import { looksLikeWarning } from "../theme/derive";
import { isColor, maxNameLength, nameProblem, toDocument } from "../theme/document";
import type { Theme } from "../theme/themes";
import { ThemePreview } from "../theme/ThemePreview";
import { Button, Checkbox, Dialog, Form, type FormErrors, FormFields, Icon, TextField } from "../ui";
import styles from "./Appearance.module.css";

/** What somebody edits: a new theme that begins like another one, or one of their own by its id. */
export interface Draft {
  title: string;
  id?: string;
  theme: Theme;
}

const colors = [
  { name: "accent", label: "Accent", hint: "Buttons and the current page." },
  {
    name: "ground",
    label: "Background tint",
    hint: "Sets the hue and strength of the tint. The background stays light or dark.",
  },
  { name: "rail", label: "Left bar", hint: "A light colour gets darker." },
] as const;
const withoutProblem = {
  invalid_name: "name",
  invalid_accent: "accent",
  invalid_ground: "ground",
  invalid_rail: "rail",
  invalid_contrast: "contrast",
};

interface ThemeEditorProps {
  draft: Draft;
  onClose: () => void;
  onSaved: (after: OwnThemes, name: string) => void;
}

/** Changes a theme and shows what comes out of it meanwhile. Nothing else on the page changes before it is saved. */
export function ThemeEditor({ draft, onClose, onSaved }: ThemeEditorProps) {
  const { api } = useSession();
  const [values, setValues] = useState(draft.theme);
  /** The last colours that were complete, because one is not while somebody types it. */
  const [shown, setShown] = useState(draft.theme);
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  const change = (changes: Partial<Theme>) => {
    const next = { ...values, ...changes };
    setValues(next);
    setShown({
      ...next,
      ...Object.fromEntries(
        colors.map(({ name }) => [name, isColor(next[name]) ? next[name].toLowerCase() : shown[name]]),
      ),
    });
  };
  const validate = () => {
    const problem = nameProblem(values.name.trim());
    return Object.fromEntries([
      ...(problem === undefined ? [] : [["name", problem]]),
      ...colors.filter(({ name }) => !isColor(values[name])).map(({ name }) => [name, "Enter a colour like #a8d1f7."]),
    ]) as Record<string, string>;
  };
  const save = async () => {
    setPending(true);
    try {
      const path = `/api/account/themes${draft.id === undefined ? "" : `/${draft.id}`}`;
      const after = await api.request<OwnThemes>(path, {
        method: draft.id === undefined ? "POST" : "PUT",
        body: toDocument(values),
      });
      onSaved(after, values.name.trim());
    } catch (error) {
      setErrors(toFormErrors(error, withoutProblem));
      setPending(false);
    }
  };

  return (
    <Dialog open wide title={draft.title} onClose={onClose}>
      <div className={styles.editor}>
        <Form
          pending={pending}
          errors={errors}
          validate={validate}
          onSubmit={() => {
            void save();
          }}
        >
          <FormFields saving={pending}>
            <div className={styles.fields}>
              <TextField
                name="name"
                label="Name"
                data-autofocus
                maxLength={maxNameLength * 2}
                value={values.name}
                onChange={({ target }) => {
                  change({ name: target.value });
                }}
              />
              {colors.map(({ name, label, hint }) => (
                <div key={name} className={styles.color}>
                  <TextField
                    name={name}
                    label={label}
                    hint={hint}
                    code
                    spellCheck={false}
                    autoCapitalize="none"
                    value={values[name]}
                    onChange={({ target }) => {
                      change({ [name]: target.value.trim() });
                    }}
                  />
                  <input
                    type="color"
                    aria-label={`${label}: pick a colour`}
                    value={shown[name]}
                    onChange={({ target }) => {
                      change({ [name]: target.value });
                    }}
                  />
                </div>
              ))}
              <Checkbox
                name="contrast"
                label="Stronger contrast"
                checked={values.contrast === "high"}
                onChange={({ target }) => {
                  change({ contrast: target.checked ? "high" : "normal" });
                }}
                hint="Black or white text, and clearer lines."
              />
            </div>
          </FormFields>
          {/* Always there, so that screen readers notice what comes into it. */}
          <div role="status" className={styles.note}>
            {looksLikeWarning(shown.accent) && (
              <p>
                <Icon name="warning" />
                This accent looks like the colour of warnings, at least for some people. Warnings also have an icon or a
                text.
              </p>
            )}
          </div>
          <div className={styles.actions}>
            <Button type="submit" variant="primary" pending={pending}>
              Save theme
            </Button>
            <Button onClick={onClose}>Cancel</Button>
          </div>
        </Form>
        <div className={styles.live}>
          <ThemePreview theme={shown} />
        </div>
      </div>
    </Dialog>
  );
}
