import { useState } from "react";

import { toFormErrors } from "../api/failures";
import type { ConnectionDetails, IdentitySetup } from "../api/types";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { usePageNavigate } from "../app/late";
import { useUnsavedChanges } from "../app/useUnsavedChanges";
import {
  connectionErrorFields,
  type ConnectionValues,
  newConnection,
  toConnectionInput,
  toConnectionValues,
} from "./connection";
import { ConnectionForm } from "./ConnectionForm";
import { justMade } from "./NextSteps";
import type { HostKey } from "./TunnelFields";
import { inDemo } from "../demo";
import { useSession } from "../session/session";
import { type SqlHelpAnswer, sqlHelpPath } from "../sqlhelp/types";
import { type FormErrors, useToast } from "../ui";
import { useConnectionTest } from "./useConnectionTest";

/** Creates a connection, or changes the given one. */
export function ConnectionEditor({ connection }: { connection?: ConnectionDetails }) {
  const { api } = useSession();
  const connections = useConnections();
  const navigate = usePageNavigate();
  const toast = useToast();
  const [initial] = useState(() => (connection === undefined ? newConnection : toConnectionValues(connection)));
  const { test, known, start } = useConnectionTest(initial, connection?.id);
  const help = useResource<SqlHelpAnswer>(inDemo ? undefined : sqlHelpPath);
  const [saving, setSaving] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [changed, setChanged] = useState(false);
  const { dialog, leave } = useUnsavedChanges(changed);

  async function save(values: ConnectionValues) {
    setSaving(true);
    try {
      const { id, name } = await api.request<ConnectionDetails>(
        connection === undefined ? "/api/connections" : `/api/connections/${connection.id}`,
        { method: connection === undefined ? "POST" : "PUT", body: toConnectionInput(values, initial) },
      );
      connections.reload();
      leave();
      if (connection === undefined) {
        // The list says that it is there, and what comes next.
        await navigate("/connections", { state: justMade(id, known(values)) });
      } else {
        toast("success", `${name} was saved.`);
        await navigate("/connections");
      }
    } catch (error) {
      setErrors(toFormErrors(error, connectionErrorFields));
      setSaving(false);
    }
  }

  return (
    <div
      onInput={() => {
        setChanged(true);
      }}
    >
      <ConnectionForm
        initial={initial}
        {...(connection === undefined
          ? {}
          : { editing: connection.has_password ? "with-password" : "without-password" })}
        certificateExpires={connection?.client_certificate_expires_at}
        hostKeyFingerprint={connection?.ssh_host_key_fingerprint}
        readHostKey={(host, port) =>
          api.request<HostKey>("/api/connections/ssh-host-key", { method: "POST", body: { host, port } })
        }
        sqlHelp={help.data?.settings ?? undefined}
        test={test}
        onTest={start}
        saving={saving}
        errors={errors}
        onSave={(values) => {
          void save(values);
        }}
        onPrepareIdentity={(replaces) =>
          api.request<IdentitySetup>("/api/connections/identity-setup", { method: "POST", body: { replaces } })
        }
        onCancel={() => {
          void navigate("/connections");
        }}
      />
      {dialog}
    </div>
  );
}
