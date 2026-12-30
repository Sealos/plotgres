import { useState } from "react";
import { Link } from "react-router";

import { describeError } from "../api/failures";
import type { Delivery, EmailSettings } from "../api/types";
import { useResource } from "../api/useResource";
import { PagedView } from "../app/PagedView";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { SectionList } from "../app/SectionList";
import { useSection } from "../app/sectionsContext";
import { RowName } from "../app/RowName";
import { TimeAgo } from "../app/TimeAgo";
import { inDemo } from "../demo";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Badge, Button, EmptyState, Fold, Form, type FormErrors, ListTable, useToast } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { type DeliveryPage, describeKind, describeRecipient, statusNames } from "./deliveries";
import { type EmailAnswer, emailPath } from "./email";
import { fromVariables } from "./byServer";
import { ApiSettings } from "./ApiSettings";
import { EmbeddingSettings } from "./EmbeddingSettings";
import { GroupSettings } from "./GroupSettings";
import { PublicLinkSettings } from "./PublicLinkSettings";
import styles from "./settings.module.css";
import { SignInSettings } from "./SignInSettings";
import { SlackSettings } from "./SlackSettings";
import { SqlHelpSettings } from "./SqlHelpSettings";
import { WebhookSettings } from "./WebhookSettings";

/** What whoever runs the server configured, for administrators. */
export function SettingsPage() {
  const { user } = useSession();
  return user.role === "administrator" ? <Settings /> : <NotFoundPage />;
}

function Settings() {
  usePageTitle("Settings");
  const email = useResource<EmailAnswer>(emailPath);
  return (
    <>
      <PageHeader
        title="Settings"
        description="How people sign in, where messages go, and what programs and other sites may do. Settings without a button are environment variables. Change them on the server, then restart Plotgres. With Docker, recreate the container: restarting it is not enough."
      />
      <SectionList>
        <SignInSettings />
        {!inDemo && <GroupSettings />}
        <ResourceView
          resource={email}
          loading="Loading the settings for email"
          failed="The settings for email could not be loaded"
        >
          {({ settings }) => (
            <div className={styles.group}>
              <PageSection
                id="email"
                title="Email"
                description="For links to choose a password, and to tell people that they have an account."
              >
                {settings === null ? (
                  <p>
                    Email is not set up, so Plotgres sends no emails, and you have to tell people yourself how to sign
                    in. To set it up, whoever runs Plotgres sets the mail server (<code>PLOTGRES_SMTP_HOST</code>), the
                    address that messages come from (<code>PLOTGRES_SMTP_FROM</code>) and the public address of Plotgres
                    for the links in them (<code>PLOTGRES_PUBLIC_URL</code>).
                  </p>
                ) : (
                  <Email settings={settings} />
                )}
              </PageSection>
            </div>
          )}
        </ResourceView>
        <SlackSettings />
        {!inDemo && <WebhookSettings />}
        {!inDemo && <PublicLinkSettings />}
        {!inDemo && <EmbeddingSettings />}
        {!inDemo && <ApiSettings />}
        {!inDemo && <SqlHelpSettings />}
        <Messages />
      </SectionList>
    </>
  );
}

const tlsNames: Record<EmailSettings["tls"], string> = {
  starttls: "STARTTLS, required",
  tls: "TLS",
  disable: "None: everyone on the way can read the messages",
};

function Email({
  settings: { host, port, tls, username, from, allowed_domains: domains },
}: {
  settings: EmailSettings;
}) {
  const facts: [string, string, string][] = [
    ["Server", `${host}, port ${String(port)}`, "PLOTGRES_SMTP_HOST"],
    ["Encryption", tlsNames[tls], "PLOTGRES_SMTP_TLS"],
    ["User", username === "" ? "None" : username, "PLOTGRES_SMTP_USERNAME"],
    ["Password", username === "" ? "None" : "Set, not shown", "PLOTGRES_SMTP_PASSWORD"],
    ["From", from, "PLOTGRES_SMTP_FROM"],
    [
      "Recipients",
      domains.length === 0 ? "Every domain" : `Only at ${domains.join(", ")}`,
      "PLOTGRES_SMTP_ALLOWED_DOMAINS",
    ],
  ];
  return (
    <>
      <p>Messages come from {from}.</p>
      <Fold title={fromVariables}>
        <dl className={styles.facts}>
          {facts.map(([name, value, variable]) => (
            <div key={name}>
              <dt>{name}</dt>
              <dd>
                {value} <code className={styles.variable}>{variable}</code>
              </dd>
            </div>
          ))}
        </dl>
      </Fold>
      <TestMessage />
    </>
  );
}

function TestMessage() {
  const { api, user } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function send() {
    setPending(true);
    try {
      await api.request("/api/email/test", { method: "POST" });
      setErrors(undefined);
      toast("success", `The server accepted a test message to ${user.email}. Look for it there.`);
    } catch (error) {
      setErrors({ form: describeError(error) });
    }
    setPending(false);
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      onSubmit={() => {
        void send();
      }}
    >
      <div>
        <Button type="submit" pending={pending}>
          Send a test to {user.email}
        </Button>
      </div>
    </Form>
  );
}

function Messages() {
  useSection("messages", "Messages");
  return (
    <>
      <h2 id="messages" tabIndex={-1} className={styles.heading}>
        Messages
      </h2>
      <PagedView<DeliveryPage, Delivery>
        path="/api/deliveries"
        itemsOf={({ deliveries }) => deliveries}
        loading="Loading the messages"
        failed="The messages could not be loaded"
        more="Show older ones"
      >
        {(deliveries) =>
          deliveries.length === 0 ? (
            <EmptyState title="No messages">
              Messages from the last 30 days appear here, including those that could not be sent.
            </EmptyState>
          ) : (
            <ListTable
              label="Messages"
              edge
              items={deliveries}
              keyOf={({ id }) => id}
              columns={[
                {
                  header: "Message",
                  cell: (delivery) => (
                    <RowName
                      icon="mail"
                      detail={
                        <>
                          {delivery.channel !== "email" || delivery.kind === "alert" ? "For" : "To"}{" "}
                          <Link to={`/users/${delivery.user.id}`}>{delivery.user.name}</Link>,{" "}
                          {describeRecipient(delivery)}
                          {delivery.error !== null && <span className={styles.detail}>{delivery.error}</span>}
                        </>
                      }
                    >
                      {describeKind(delivery)}
                    </RowName>
                  ),
                },
                { header: "Status", cell: (delivery) => <Status delivery={delivery} /> },
                { header: "Asked for", cell: ({ created_at }) => <TimeAgo time={created_at} />, wideOnly: true },
              ]}
            />
          )
        }
      </PagedView>
    </>
  );
}

function Status({ delivery: { status, attempts, next_attempt_at: next } }: { delivery: Delivery }) {
  return (
    <>
      {status === "failed" ? <Badge tone="warning">{statusNames[status]}</Badge> : statusNames[status]}
      {status === "waiting" && attempts > 0 && next !== null && (
        <span className={styles.detail}>
          {attempts === 1 ? "1 attempt" : `${String(attempts)} attempts`}, next <TimeAgo time={next} />
        </span>
      )}
    </>
  );
}
