import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";

import { IconButton } from "./Button";
import { cx } from "./cx";
import { Icon } from "./Icon";
import { useTopDialog } from "./openDialogs";
import styles from "./Toast.module.css";
import { type ShowToast, ToastContext } from "./toastContext";

const duration = 6000;

interface Toast {
  id: number;
  tone: "success" | "error";
  message: string;
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<readonly Toast[]>([]);
  // Set only when a toast is added, so that dismissing one does not repeat another.
  const [announced, setAnnounced] = useState<{ success?: Toast; error?: Toast }>({});
  const nextId = useRef(0);
  const region = useRef<HTMLDivElement>(null);
  const dialog = useTopDialog();

  const [host, setHost] = useState(dialog);
  if (host !== dialog) {
    // The regions move, and would be read again with what they contain.
    setHost(dialog);
    setAnnounced({});
  }

  const show = useCallback<ShowToast>((tone, message) => {
    nextId.current += 1;
    const toast = { id: nextId.current, tone, message };
    setToasts((current) => [...current, toast]);
    setAnnounced((current) => ({ ...current, [tone]: toast }));
  }, []);
  const dismiss = useCallback((id: number) => {
    setToasts((current) => current.filter((toast) => toast.id !== id));
    setAnnounced(({ success, error }) => ({
      ...(success && success.id !== id && { success }),
      ...(error && error.id !== id && { error }),
    }));
  }, []);

  // Opening it again puts it above a menu that was opened meanwhile, but would take
  // the focus from someone who is about to dismiss a toast.
  useEffect(() => {
    if (toasts.length > 0 && region.current?.contains(document.activeElement) === true) {
      return;
    }
    region.current?.togglePopover(false);
    region.current?.togglePopover(toasts.length > 0);
  }, [toasts, host]);

  const list = (tone: Toast["tone"]) =>
    toasts
      .filter((toast) => toast.tone === tone)
      .map((toast) => <ToastMessage key={toast.id} toast={toast} onDismiss={dismiss} />);
  // The key makes the same message count as a change when it is shown again.
  const announcement = (toast: Toast | undefined) => toast && <span key={toast.id}>{toast.message}</span>;

  const regions = (
    <>
      <div ref={region} popover="manual" className={styles.region}>
        {list("success")}
        {list("error")}
      </div>
      {/* Always present and outside the popover: screen readers only announce
          changes inside regions they already know. */}
      <div className="visually-hidden" role="status">
        {announcement(announced.success)}
      </div>
      <div className="visually-hidden" role="alert">
        {announcement(announced.error)}
      </div>
    </>
  );

  return (
    <ToastContext value={show}>
      {children}
      {/* A modal dialog blocks everything outside it, so toasts go inside. */}
      {host === undefined ? regions : createPortal(regions, host)}
    </ToastContext>
  );
}

function ToastMessage({ toast, onDismiss }: { toast: Toast; onDismiss: (id: number) => void }) {
  const { id, tone, message } = toast;
  const [held, setHeld] = useState(false);

  useEffect(() => {
    if (tone === "error" || held) {
      return;
    }
    const timer = window.setTimeout(() => {
      onDismiss(id);
    }, duration);
    return () => {
      window.clearTimeout(timer);
    };
  }, [id, tone, held, onDismiss]);

  return (
    <div
      className={cx(styles.toast, styles[tone])}
      onPointerEnter={() => {
        setHeld(true);
      }}
      onPointerLeave={() => {
        setHeld(false);
      }}
      onFocus={() => {
        setHeld(true);
      }}
      onBlur={() => {
        setHeld(false);
      }}
    >
      <Icon name={tone === "success" ? "check" : "error"} />
      <p>{message}</p>
      <IconButton
        icon="close"
        label="Dismiss"
        onClick={() => {
          onDismiss(id);
        }}
      />
    </div>
  );
}
