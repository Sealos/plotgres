import { useState } from "react";

import { toFormErrors } from "../api/failures";
import { useResource } from "../api/useResource";
import { PagedView } from "../app/PagedView";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { LinkTable } from "../sharing/LinkTable";
import { linksPath, type ShareLink, type ShareLinkPage, type SharingSettings, sharingPath } from "../sharing/types";
import { Button, Checkbox, EmptyState, Form, type FormErrors, FormFields, TextArea, textOf, useToast } from "../ui";
import { explained } from "./byServer";
import styles from "./settings.module.css";

/** The sites in a list that someone typed, one in each line or separated by commas. */
export const sitesIn = (text: string): string[] => text.split(/[\s,]+/).filter((site) => site !== "");

/** Whether there are public links, which sites may show them, and all that people made. */
export function PublicLinkSettings() {
  const sharing = useResource<SharingSettings>(sharingPath);
  const [revoked, setRevoked] = useState(0);
  return (
    <ResourceView
      resource={sharing}
      loading="Loading the settings for public links"
      failed="The settings for public links could not be loaded"
    >
      {(settings) => (
        <div className={styles.group}>
          <PageSection
            id="public-links"
            title="Public links"
            description="With a public link, people without an account see a dashboard. Editors make them, for data that they have access to."
          >
            <Settings key={JSON.stringify(settings)} settings={settings} onChange={sharing.replace} />
            <PagedView<ShareLinkPage, ShareLink>
              key={revoked}
              path={linksPath}
              itemsOf={({ links }) => links}
              loading="Loading the public links"
              failed="The public links could not be loaded"
              more="Show older ones"
            >
              {(links) =>
                links.length === 0 ? (
                  <EmptyState title="No public links">
                    Links that people make appear here, and you can revoke them.
                  </EmptyState>
                ) : (
                  <LinkTable
                    isWhole
                    links={links}
                    enabled={settings.enabled}
                    onRevoked={() => {
                      setRevoked((count) => count + 1);
                    }}
                  />
                )
              }
            </PagedView>
          </PageSection>
        </div>
      )}
    </ResourceView>
  );
}

function Settings({
  settings,
  onChange,
}: {
  settings: SharingSettings;
  onChange: (settings: SharingSettings) => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const isFixed = settings.enabled_source === "environment";
  const areSitesFixed = settings.embed_origins_source === "environment";

  async function save(values: FormData) {
    setPending(true);
    try {
      const saved = await api.request<SharingSettings>(sharingPath, {
        method: "PUT",
        body: {
          ...(isFixed ? {} : { enabled: values.has("enabled") }),
          ...(areSitesFixed ? {} : { embed_origins: sitesIn(textOf(values, "embed_origins")) }),
        },
      });
      setErrors(undefined);
      toast("success", saved.enabled ? "Saved. Public links are allowed." : "Saved. No public link works.");
      onChange(saved);
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_embed_origins: "embed_origins" }));
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      onSubmit={(values) => {
        void save(values);
      }}
    >
      <FormFields saving={pending}>
        <Checkbox
          name="enabled"
          label="Allow public links"
          defaultChecked={settings.enabled}
          disabled={isFixed}
          hint={explained(
            "If you turn this off, all links stop immediately. They work again when you turn it back on.",
            isFixed && "PLOTGRES_PUBLIC_LINKS",
          )}
        />
        <TextArea
          name="embed_origins"
          label="Sites that may show dashboards in a frame"
          optional
          code
          rows={3}
          spellCheck={false}
          defaultValue={settings.embed_origins.join("\n")}
          disabled={areSitesFixed}
          placeholder="https://intranet.example.com"
          hint={explained(
            "One per line, with https:// and without a path. If the list is empty, no other site can show a dashboard.",
            areSitesFixed && "PLOTGRES_EMBED_ORIGINS",
          )}
        />
      </FormFields>
      {!(isFixed && areSitesFixed) && (
        <div>
          <Button type="submit" variant="primary" pending={pending}>
            Save
          </Button>
        </div>
      )}
    </Form>
  );
}
