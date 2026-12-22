import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";

import { IconButton } from "./Button";
import { cx } from "./cx";
import { Icon } from "./Icon";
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
  const nextId = useRef(0);
  const region = useRef<HTMLDivElement>(null);

  const show = useCallback<ShowToast>((tone, message) => {
    nextId.current += 1;
    const id = nextId.current;
    setToasts((current) => [...current, { id, tone, message }]);
  }, []);
  const dismiss = useCallback((id: number) => {
    setToasts((current) => current.filter((toast) => toast.id !== id));
  }, []);

  // Opening it again puts it above a dialog that was opened meanwhile.
  useEffect(() => {
    region.current?.togglePopover(false);
    region.current?.togglePopover(toasts.length > 0);
  }, [toasts]);

  const list = (tone: Toast["tone"]) =>
    toasts
      .filter((toast) => toast.tone === tone)
      .map((toast) => <ToastMessage key={toast.id} toast={toast} onDismiss={dismiss} />);

  return (
    <ToastContext value={show}>
      {children}
      <div ref={region} popover="manual" className={styles.region}>
        {list("success")}
        {list("error")}
      </div>
      {/* Always present and outside the popover: screen readers only announce
          changes inside regions they already know. */}
      <div className="visually-hidden" role="status">
        <Announcement toast={toasts.findLast((toast) => toast.tone === "success")} />
      </div>
      <div className="visually-hidden" role="alert">
        <Announcement toast={toasts.findLast((toast) => toast.tone === "error")} />
      </div>
    </ToastContext>
  );
}

// The key makes the same message count as a change when it is shown again.
function Announcement({ toast }: { toast: Toast | undefined }) {
  return toast && <span key={toast.id}>{toast.message}</span>;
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
