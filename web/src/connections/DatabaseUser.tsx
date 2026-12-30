import type { ReactNode } from "react";

import { useResource } from "../api/useResource";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { describeWarning } from "./connection";
import { CopyField } from "../app/CopyField";
import { Button, Icon } from "../ui";
import styles from "./DatabaseUser.module.css";
import { type Right, type RightsAnswer, sourceOf, titleOf, whoRuns } from "./rights";

/** What the user of a connection may do in the database besides reading, and the SQL to revoke it. */
export function DatabaseUser({ connectionId }: { connectionId: string }) {
  const rights = useResource<RightsAnswer>(`/api/connections/${connectionId}/rights`);
  return (
    <ResourceView resource={rights} loading="Looking at the rights of the database user" failed="The rights could not be read">
      {({ role, rights: found, cut, refusal, warnings }) => {
        const own = found.filter(({ source }) => source !== "public");
        const everybody = found.filter(({ source }) => source === "public");
        return (
          <div className={styles.page}>
            <div className={styles.intro}>
              <p>
                Plotgres only needs to read. Whatever else <strong>{role}</strong> may do, people who write SQL here can do too. Below is what it may do, with SQL that takes
                it away. <strong>Plotgres never runs this SQL.</strong> Give it to the database administrator.
              </p>
              <Button pending={rights.loading} onClick={rights.reload}>Look again</Button>
            </div>
            {refusal !== null && <Note tone="danger" title="Plotgres does not use this connection">{refusal}</Note>}
            {warnings.map((warning) => <Note key={warning.code} tone="warning" title="It may reach the data of Plotgres">{describeWarning(warning)}</Note>)}
            <PageSection title="More than reading" description={`What ${role} may do because someone gave it to this user or to a group of it.`}>
              {own.length === 0
                ? <p className={styles.good}><Icon name="check" /> Nothing. This user can only read.</p>
                : <Rights rights={own} role={role} />}
            </PageSection>
            {everybody.length > 0 && (
              <PageSection
                title="What every role may do"
                description="PostgreSQL grants some rights to every role. You can only revoke them for all roles, not for one. Other programs may need them, so ask before you run this."
              >
                <Rights rights={everybody} role={role} />
              </PageSection>
            )}
            {cut && <p>There are more. Revoke these first, then check again.</p>}
          </div>
        );
      }}
    </ResourceView>
  );
}

function Note({ tone, title, children }: { tone: "warning" | "danger"; title: string; children: ReactNode }) {
  return (
    <div className={styles.note} data-tone={tone}>
      <Icon name={tone === "danger" ? "error" : "warning"} />
      <div>
        <h2>{title}</h2>
        <p>{children}</p>
      </div>
    </div>
  );
}

const linesFor = (sql: string) => Math.min(12, sql.split("\n").length + 2);

function Rights({ rights, role }: { rights: readonly Right[]; role: string }) {
  return (
    <ul className={styles.rights}>
      {rights.map((right, index) => {
        const { sql, group_sql: ofGroup, objects, count } = right;
        const title = titleOf(right);
        return (
          <li key={index}>
            <h3>{title}</h3>
            {objects.length > 0 && <p className={styles.objects}><code>{objects.join(", ")}</code>{count > objects.length && ` and ${String(count - objects.length)} more`}</p>}
            <p>{sourceOf(right, role)}</p>
            <details>
              <summary>SQL to revoke it<span className="visually-hidden">: {title}</span></summary>
              <div><CopyField name={`sql-${String(index)}`} label={ofGroup === null ? "SQL" : "Either take the user out of the group"} value={sql} hint={whoRuns(right)} rows={linesFor(sql)} wrap copy="Copy SQL" copied="The SQL was copied." />
                {ofGroup !== null && <CopyField name={`group-sql-${String(index)}`} label="Or revoke it for everyone in the group" value={ofGroup} hint={whoRuns(right, true)} rows={linesFor(ofGroup)} wrap copy="Copy SQL for the group" copied="The SQL was copied." />}
              </div>
            </details>
          </li>
        );
      })}
    </ul>
  );
}
