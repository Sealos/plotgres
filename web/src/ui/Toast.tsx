import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";

import { Button, IconButton } from "./Button";
import { cx } from "./cx";
import { Icon } from "./Icon";
import { useTopDialog } from "./openDialogs";
import styles from "./Toast.module.css";
import { type ShowToast, ToastContext, type ToastOptions } from "./toastContext";

const duration = 6000;
/** For one with a button, which takes longer to read and to reach. */
const durationWithAction = 12_000;
/** How long the regions must stay in place before a screen reader notices changes. */
const settling = 100;

/** Counts down each time it is started, until it is stopped, and goes on from there the next time. */
function createCountdown(left: number) {
  return (onEnd: () => void) => {
    const startedAt = performance.now();
    const timer = window.setTimeout(onEnd, left);
    return () => {
      window.clearTimeout(timer);
      left -= performance.now() - startedAt;
    };
  };
}

interface Toast {
  id: number;
  /** Belongs to the toast, because its element is a new one each time a dialog opens or closes. */
  countDown: ReturnType<typeof createCountdown>;
  tone: "success" | "error";
  message: string;
  passes: boolean;
  action: ToastOptions["action"];
}

/** Its toasts go away with it, and what still wants to show one then is ignored. */
export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<readonly Toast[]>([]);
  // The latest toasts only, so that dismissing one does not repeat another.
  const [waiting, setWaiting] = useState<readonly Toast[]>([]);
  const [announced, setAnnounced] = useState<readonly Toast[]>([]);
  const nextId = useRef(0);
  const region = useRef<HTMLDivElement>(null);
  const dialog = useTopDialog();

  const [host, setHost] = useState(dialog);
  if (host !== dialog) {
    // The regions move, and would be read again with what they contain.
    setHost(dialog);
    setAnnounced([]);
  }
  // A toast may be raised by what closes or opens a dialog. Screen readers ignore
  // what a region contains when it arrives, so the text follows once it has moved.
  useEffect(() => {
    if (waiting.length === 0) {
      return;
    }
    const timer = window.setTimeout(() => {
      setAnnounced(waiting);
      setWaiting([]);
    }, settling);
    return () => {
      window.clearTimeout(timer);
    };
  }, [waiting, host]);

  const show = useCallback<ShowToast>((tone, message, { passes = tone === "success", action } = {}) => {
    nextId.current += 1;
    const toast = {
      id: nextId.current,
      countDown: createCountdown(action === undefined ? duration : durationWithAction),
      tone,
      message,
      passes,
      action,
    };
    const others = (current: readonly Toast[]) =>
      current.filter((other) => other.tone !== tone || other.message !== message || other.action !== undefined);
    setToasts((current) => [...others(current), toast]);
    setWaiting((current) => [...others(current), toast]);
    setAnnounced(others);
  }, []);
  const dismiss = useCallback((id: number) => {
    const others = (current: readonly Toast[]) => current.filter((toast) => toast.id !== id);
    setToasts(others);
    setWaiting(others);
    setAnnounced(others);
  }, []);

  // Opening it again puts it above a menu that was opened meanwhile, but would take
  // the focus from someone who is about to dismiss a toast.
  useEffect(() => {
    if (toasts.length > 0 && region.current?.contains(document.activeElement) === true) {
      return;
    }
    // The dialog around it can be gone together with the list that it was about. It then moves at once,
    // and this runs again.
    if (region.current?.isConnected === true) {
      region.current.togglePopover(false);
      region.current.togglePopover(toasts.length > 0);
    }
  }, [toasts, host]);

  const list = (tone: Toast["tone"]) =>
    toasts
      .filter((toast) => toast.tone === tone)
      .map((toast) => <ToastMessage key={toast.id} toast={toast} onDismiss={dismiss} />);
  // The key makes the same message count as a change when it is shown again.
  const announcements = (tone: Toast["tone"]) =>
    announced
      .filter((toast) => toast.tone === tone)
      .map(({ id, message, action }) => (
        <p key={id}>
          {message}
          {action !== undefined && ` ${action.label} is at the end of the page.`}
        </p>
      ));

  const regions = (
    <>
      <div ref={region} popover="manual" className={styles.region}>
        {list("success")}
        {list("error")}
      </div>
      {/* Always present and outside the popover: screen readers only announce
          changes inside regions they already know. */}
      <div className="visually-hidden" role="status">
        {announcements("success")}
      </div>
      <div className="visually-hidden" role="alert">
        {announcements("error")}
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
  const { id, countDown, tone, message, passes, action } = toast;
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const stays = !passes || hovered || focused;

  useEffect(
    () =>
      stays
        ? undefined
        : countDown(() => {
            onDismiss(id);
          }),
    [id, countDown, stays, onDismiss],
  );

  return (
    <div
      className={cx(styles.toast, styles[tone])}
      onPointerEnter={() => {
        setHovered(true);
      }}
      onPointerLeave={() => {
        setHovered(false);
      }}
      onFocus={() => {
        setFocused(true);
      }}
      onBlur={() => {
        setFocused(false);
      }}
    >
      <Icon name={tone === "success" ? "check" : "error"} />
      <p>{message}</p>
      {action !== undefined && (
        <Button
          onClick={() => {
            onDismiss(id);
            action.onSelect();
          }}
        >
          {action.label}
        </Button>
      )}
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
