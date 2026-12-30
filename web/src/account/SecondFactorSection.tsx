import { useRef, useState } from "react";

import { toFormErrors } from "../api/failures";
import type { OwnSignIn, SecondFactorSetup } from "../api/types";
import { PageSection } from "../app/PageSection";
import { exactTime } from "../app/time";
import { AppSetup } from "../secondFactor/AppSetup";
import { OwnProof, proofErrorFields, proofOf, proofRequired } from "../secondFactor/OwnProof";
import { RecoveryCodes } from "../secondFactor/RecoveryCodes";
import { useSession } from "../session/session";
import { Button, Dialog, Form, type FormErrors, requireFields, useToast } from "../ui";
import styles from "./AccountPage.module.css";

const path = "/api/account/second-factor";
const fewCodes = 3;

/** A code from an app, asked for together with the password. */
export function SecondFactorSection({
  factor,
  onChanged,
}: {
  factor: NonNullable<OwnSignIn["second_factor"]>;
  onChanged: () => void;
}) {
  const [asking, setAsking] = useState<"setup" | "remove">();
  const region = useRef<HTMLElement>(null);
  const toast = useToast();
  const { since, recovery_codes: codes, required } = factor;
  /** The codes are shown only once, so nothing but the end closes the dialog from when they are asked for. */
  const [codesStep, setCodesStep] = useState<"asked" | "shown">();
  const close = () => {
    setAsking(undefined);
    setCodesStep(undefined);
  };
  return (
    <PageSection
      ref={region}
      id="second-factor"
      title="Two-factor authentication (2FA)"
      description="A code from an app on your phone, asked for after your password. Someone who learns your password still cannot sign in."
    >
      {since === null ? (
        <>
          <p>Not set up.{required ? " This server requires one the next time you sign in with your password." : ""}</p>
          <div>
            <Button
              icon="key"
              onClick={() => {
                setAsking("setup");
              }}
            >
              Set up an app
            </Button>
          </div>
        </>
      ) : (
        <>
          <p>
            On since {exactTime(since)}. You have{" "}
            {codes === 0 ? "no recovery codes" : codes === 1 ? "1 recovery code" : `${String(codes)} recovery codes`}{" "}
            left.
          </p>
          {codes < fewCodes && (
            <p className={styles.notice}>
              <strong>Set up the app again to get new recovery codes.</strong> Without them, only an administrator can
              help you if you lose your phone.
            </p>
          )}
          <div className={styles.actions}>
            <Button
              onClick={() => {
                setAsking("setup");
              }}
            >
              Set up again
            </Button>
            {required ? null : (
              <Button
                variant="danger"
                onClick={() => {
                  setAsking("remove");
                }}
              >
                Turn off
              </Button>
            )}
          </div>
        </>
      )}
      <Dialog
        open={asking === "setup"}
        title={codesStep === "shown" ? "Store your recovery codes" : "Set up two-factor authentication"}
        dismissible={codesStep === undefined}
        onClose={close}
      >
        <SetUp
          isActive={since !== null}
          onCodes={(step) => {
            setCodesStep(step);
            if (step === "shown") {
              onChanged();
            }
          }}
          onDone={() => {
            close();
            toast("success", "Two-factor authentication is on. Other browsers were signed out.");
          }}
        />
      </Dialog>
      <Dialog open={asking === "remove"} title="Turn off two-factor authentication?" onClose={close}>
        <Remove
          onDone={() => {
            close();
            onChanged();
            toast("success", "Two-factor authentication is off. Other browsers were signed out.");
            region.current?.focus();
          }}
        />
      </Dialog>
    </PageSection>
  );
}

function Proof({
  withCode,
  submit,
  label,
  danger = false,
  onDone,
}: {
  withCode: boolean;
  submit: (body: object) => Promise<void>;
  label: string;
  danger?: boolean;
  onDone?: () => void;
}) {
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function send(values: FormData) {
    setPending(true);
    try {
      await submit(proofOf(values));
      onDone?.();
    } catch (error) {
      setErrors(toFormErrors(error, proofErrorFields));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, proofRequired(values))}
      onSubmit={(values) => {
        void send(values);
      }}
    >
      <OwnProof label="Your password" needsCode={withCode} autoFocus />
      <div>
        <Button type="submit" variant={danger ? "danger" : "primary"} pending={pending}>
          {label}
        </Button>
      </div>
    </Form>
  );
}

function SetUp({
  isActive,
  onCodes,
  onDone,
}: {
  isActive: boolean;
  onCodes: (step: "asked" | "shown" | undefined) => void;
  onDone: () => void;
}) {
  const { api } = useSession();
  // What it was when the dialog opened: it changes before the recovery codes are shown.
  const [replaces] = useState(isActive);
  const [setup, setSetup] = useState<SecondFactorSetup>();
  const [codes, setCodes] = useState<readonly string[]>();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function finish(ticket: string, code: string) {
    setPending(true);
    onCodes("asked");
    try {
      const { recovery_codes: made } = await api.request<{ recovery_codes: readonly string[] }>(path, {
        method: "PUT",
        body: { ticket, code },
      });
      setCodes(made);
      onCodes("shown");
    } catch (error) {
      setErrors(toFormErrors(error, proofErrorFields));
      onCodes(undefined);
    }
    setPending(false);
  }

  if (codes !== undefined) {
    return <RecoveryCodes codes={codes} onDone={onDone} />;
  }
  if (setup !== undefined) {
    return (
      <AppSetup
        setup={setup}
        pending={pending}
        errors={errors}
        onSubmit={(code) => {
          void finish(setup.ticket, code);
        }}
      />
    );
  }
  return (
    <>
      <p>
        {replaces ? "The app that you use now, and your recovery codes, stop working at the end. " : ""}
        You are signed out in every other browser. Access tokens go on working, so{" "}
        <a href="#tokens">revoke those that you do not know</a>.
      </p>
      <Proof
        withCode={replaces}
        label="Continue"
        submit={async (body) => {
          setSetup(await api.request<SecondFactorSetup>(path, { method: "POST", body }));
        }}
      />
    </>
  );
}

function Remove({ onDone }: { onDone: () => void }) {
  const { api } = useSession();
  return (
    <>
      <p>From then on, your password alone opens your account.</p>
      <Proof
        withCode
        danger
        label="Turn off"
        onDone={onDone}
        submit={async (body) => {
          await api.request(path, { method: "DELETE", body });
        }}
      />
    </>
  );
}
