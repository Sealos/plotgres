import { type ReactNode, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";

import { describeError, toFormErrors } from "../api/failures";
import type { ConnectionSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { accessNames } from "../connections/access";
import { useSession } from "../session/session";
import { roleNames } from "../shell/navigation";
import { Button, ConfirmDialog, EmptyState, Form, type FormErrors, ListTable, Select, textOf, useToast } from "../ui";
import { GroupDialog } from "./GroupDialog";
import { type GroupMapping, groupsPath, type GroupSettings as Answer, sessionOptions } from "./groups";
import styles from "./settings.module.css";

/** What groups at the sign-in providers give, and how long that lasts. */
export function GroupSettings() {
  const groups = useResource<Answer>(groupsPath);
  return (
    <ResourceView resource={groups} loading="Loading the groups" failed="The groups could not be loaded">
      {(answer) => (
        <div className={styles.group}>
          <PageSection
            id="groups"
            title="Groups"
            description="Groups at a sign-in provider can give people a role, and access to connections. They are read each time that somebody signs in there. Any other sign-in, such as with a password, ends what they gave, except for a lower role."
          >
            {answer.providers.length === 0 && answer.groups.length === 0 ? (
              <p>
                No groups are read. For that, whoever runs Plotgres sets <code>PLOTGRES_OIDC_GROUPS_CLAIM</code>, <code>PLOTGRES_MICROSOFT_GROUPS_CLAIM</code> or{" "}
                <code>PLOTGRES_SAML_GROUPS_ATTRIBUTE</code>. Google does not say in which groups people are.
              </p>
            ) : (
              <Groups answer={answer} onChanged={groups.reload} />
            )}
          </PageSection>
        </div>
      )}
    </ResourceView>
  );
}

function Groups({ answer, onChanged }: { answer: Answer; onChanged: () => void }) {
  const { api } = useSession();
  const toast = useToast();
  const connections = useResource<{ connections: readonly ConnectionSummary[] }>("/api/connections");
  const [editing, setEditing] = useState<GroupMapping | "new">();
  const [removing, setRemoving] = useState<GroupMapping>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const region = useRef<HTMLDivElement>(null);
  const { providers, groups, unread, kept } = answer;
  const nameOf = (id: string) => providers.find((provider) => provider.id === id)?.name ?? `${id}, whose groups are not read any more`;

  async function remove({ id, group }: GroupMapping) {
    setPending(true);
    try {
      await api.request(`${groupsPath}/${id}`, { method: "DELETE" });
      toast("success", `“${group}” gives nothing any more.`);
      flushSync(() => { setRemoving(undefined); });
      region.current?.focus(); // The button that was pressed goes away.
      onChanged();
    } catch (failure) {
      setError(describeError(failure));
    }
    setPending(false);
  }

  return (
    <div ref={region} tabIndex={-1} className={styles.groups}>
      <p>
        What a group gives is apart from what you give by hand: that stays when somebody leaves the group. For the access to a connection, the highest counts. A role from a group takes the place of
        the one by hand, also if it is lower.
      </p>
      {kept.length > 0 && (
        <p className={styles.problem}>
          <People people={kept} /> would not be administrator any more, but nobody else can sign in as one. Make someone else an administrator.
        </p>
      )}
      {unread.length > 0 && (
        <p className={styles.problem}>
          The groups of <People people={unread} /> could not be read at the last sign-in, so what they had stays{answer.session_hours === null ? ", without a time limit" : " until the time below is over. Only their alerts, reports and public links go on after it"}. Their pages say why.
        </p>
      )}
      {groups.length === 0 ? (
        <EmptyState title="No groups yet">Add a group to give everyone in it a role or access.</EmptyState>
      ) : (
        <ListTable
          label="Groups that give something"
          items={groups}
          keyOf={({ id }) => id}
          columns={[
            {
              header: "Group",
              cell: ({ group, provider, members }) => (
                <RowName icon="user" detail={`${nameOf(provider)}, ${members === 1 ? "1 person" : `${String(members)} people`} at the last sign-in`}>
                  <span className={styles.setting}>{group}</span>
                </RowName>
              ),
            },
            {
              header: "Gives",
              cell: ({ role, role_from_environment: fixed, access }) => (
                <>
                  {role !== null && <span className={styles.given}>{roleNames[role]}{fixed && <span className={styles.detail}>Set by the server</span>}</span>}
                  {access.map(({ connection_id: id, name, access: level }) => (
                    <span key={id} className={styles.given}>{accessNames[level]} on <Link to={`/connections/${id}/access`}>{name}</Link></span>
                  ))}
                  {role === null && access.length === 0 && "Nothing"}
                </>
              ),
            },
            {
              header: "Change",
              cell: (mapping) => (
                <span className={styles.buttons}>
                  <Button aria-label={`Change “${mapping.group}”`} onClick={() => { setEditing(mapping); }}>Change</Button>
                  {!mapping.role_from_environment && (
                    <Button
                      variant="quiet"
                      aria-label={`Remove “${mapping.group}”`}
                      onClick={() => {
                        setError(undefined);
                        setRemoving(mapping);
                      }}
                    >
                      Remove
                    </Button>
                  )}
                </span>
              ),
            },
          ]}
        />
      )}
      {providers.length > 0 && <div><Button icon="plus" onClick={() => { setEditing("new"); }}>Add a group</Button></div>}
      <SessionTime key={answer.session_hours} hours={answer.session_hours} onChanged={onChanged} />
      <GroupDialog
        open={editing !== undefined}
        mapping={editing === "new" ? undefined : editing}
        providers={providers}
        connections={connections}
        onClose={() => { setEditing(undefined); }}
        onSaved={() => {
          setEditing(undefined);
          onChanged();
        }}
      />
      <ConfirmDialog
        open={removing !== undefined}
        danger
        title={`Remove “${removing?.group ?? ""}”?`}
        confirmLabel="Remove"
        pending={pending}
        error={error}
        onCancel={() => { setRemoving(undefined); }}
        onConfirm={() => {
          if (removing !== undefined) {
            void remove(removing);
          }
        }}
      >
        <p>People lose at once what only this group gives them, and what they run with it stops. What you gave them by hand stays. Someone whose account exists only because of a group is deactivated.</p>
      </ConfirmDialog>
    </div>
  );
}

const People = ({ people }: { people: readonly { id: string; name: string }[] }): ReactNode =>
  people.map(({ id, name }, index) => <span key={id}>{index > 0 && ", "}<Link to={`/users/${id}`}>{name}</Link></span>);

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
      await api.request("/api/group-settings", { method: "PUT", body: { session_hours: chosen === "" ? null : Number(chosen) } });
      setErrors(undefined);
      toast("success", "The time was saved.");
      onChanged();
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_session_hours: "session_hours" }));
    }
    setPending(false);
  }

  return (
    <Form pending={pending} errors={errors} onSubmit={(values) => { void save(values); }}>
      <Select
        name="session_hours"
        label="People with something from a group sign in again"
        defaultValue={hours === null ? "" : String(hours)}
        options={sessionOptions(hours)}
        hint="Someone who left a group keeps what it gives until they sign in again, in any way, or longer if its groups cannot be read then. A shorter time applies at once, also to you, and pauses access tokens. Alerts, reports and public links go on after it, until that person signs in or you deactivate them."
      />
      <div><Button type="submit" pending={pending}>Save the time</Button></div>
    </Form>
  );
}
