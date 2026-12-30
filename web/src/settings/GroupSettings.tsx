import { type ReactNode, useState } from "react";
import { Link } from "react-router";

import { toFormErrors } from "../api/failures";
import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { groupsPath, type GroupSettings as Answer, sessionOptions } from "../groups/groups";
import { useSession } from "../session/session";
import { Button, Form, type FormErrors, Select, textOf, useToast } from "../ui";
import styles from "./settings.module.css";

/** How long what groups at the sign-in providers give lasts. What that is, is in the list of groups. */
export function GroupSettings() {
  const groups = useResource<Answer>(groupsPath);
  return (
    <ResourceView
      resource={groups}
      loading="Loading the settings for groups"
      failed="The settings for groups could not be loaded"
    >
      {(answer) => (
        <div className={styles.group}>
          <PageSection
            id="groups"
            title="Groups at providers"
            description="Groups at a sign-in provider can give people a role, and access to connections. They are read each time that someone signs in there. Any other sign-in, such as with a password, ends what they gave, except for a lower role."
          >
            <p>
              What each group gives is in the <Link to="/users/groups">list of groups</Link>, with those that you make
              here. No sign-in ends what those give.
            </p>
            {answer.providers.length === 0 && answer.groups.length === 0 ? (
              <p>
                No groups are read. For that, whoever runs Plotgres says where the provider names them:{" "}
                <code>PLOTGRES_MICROSOFT_GROUPS_CLAIM</code> for Microsoft, <code>PLOTGRES_SAML_GROUPS_ATTRIBUTE</code>{" "}
                for SAML, and <code>PLOTGRES_OIDC_GROUPS_CLAIM</code> for any other. Google does not say in which groups
                people are.
              </p>
            ) : (
              <>
                <Notes answer={answer} />
                <SessionTime key={answer.session_hours} hours={answer.session_hours} onChanged={groups.reload} />
              </>
            )}
          </PageSection>
        </div>
      )}
    </ResourceView>
  );
}

function Notes({ answer: { kept, unread, session_hours: hours } }: { answer: Answer }) {
  return (
    <>
      {kept.length > 0 && (
        <p className={styles.problem}>
          <People people={kept} /> would not be administrator any more, but nobody else can sign in as one. Make someone
          else an administrator.
        </p>
      )}
      {unread.length > 0 && (
        <p className={styles.problem}>
          The groups of <People people={unread} /> could not be read at the last sign-in, so what they had stays
          {hours === null
            ? ", without a time limit"
            : " until the time below is over. Only their alerts, reports and public links go on after it"}
          . Their pages say why.
        </p>
      )}
    </>
  );
}

const People = ({ people }: { people: readonly { id: string; name: string }[] }): ReactNode =>
  people.map(({ id, name }, index) => (
    <span key={id}>
      {index > 0 && ", "}
      <Link to={`/users/${id}`}>{name}</Link>
    </span>
  ));

/** How old what a provider said about someone can get. */
function SessionTime({ hours, onChanged }: { hours: number | null; onChanged: () => void }) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function save(values: FormData) {
    const chosen = textOf(values, "session_hours");
    setPending(true);
    try {
      await api.request("/api/group-settings", {
        method: "PUT",
        body: { session_hours: chosen === "" ? null : Number(chosen) },
      });
      setErrors(undefined);
      toast("success", "The time was saved.");
      onChanged();
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_session_hours: "session_hours" }));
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
      <Select
        name="session_hours"
        label="Require people in these groups to sign in again"
        defaultValue={hours === null ? "" : String(hours)}
        options={sessionOptions(hours)}
        hint="Someone who left a group keeps what it gives until they sign in again, in any way, or longer if its groups cannot be read then. A shorter time applies at once, also to you, and pauses access tokens. Alerts, reports and public links go on after it, until that person signs in or you deactivate them."
      />
      <div>
        <Button type="submit" pending={pending}>
          Save the time
        </Button>
      </div>
    </Form>
  );
}
