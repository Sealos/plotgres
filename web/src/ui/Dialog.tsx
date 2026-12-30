import { type MouseEvent, type ReactNode, useId, useLayoutEffect, useRef, useState } from "react";

import { Button, IconButton } from "./Button";
import { cx } from "./cx";
import styles from "./Dialog.module.css";
import formStyles from "./Form.module.css";
import { Icon } from "./Icon";
import { addOpenDialog, whileMovingFocus } from "./openDialogs";

interface DialogProps {
  open: boolean;
  /** Called on Escape, on the close button and on a click outside. The parent then sets `open`. */
  onClose: () => void;
  title: string;
  wide?: boolean;
  /** Hides the title and the close button. The title still names it for screen readers. */
  bare?: boolean;
  /** False if only the content can close it. Then there is no close button, and Escape and a click outside do nothing. */
  dismissible?: boolean;
  /**
   * What is lost when it closes. A click outside happens easily, so it then asks first. Without
   * this, it asks if something was entered. False if nothing is lost, or `onClose` itself asks.
   */
  loses?: string | false;
  role?: "dialog" | "alertdialog";
  /** Buttons, the main one last. */
  actions?: ReactNode;
  children: ReactNode;
}

/**
 * A modal dialog. The browser keeps the focus inside and returns it afterwards.
 * The first control gets the focus, unless another has `data-autofocus`.
 * Content is unmounted while closed, so it starts fresh each time.
 */
export function Dialog({
  open,
  onClose,
  title,
  wide = false,
  bare = false,
  dismissible = true,
  loses,
  role = "dialog",
  actions,
  children,
}: DialogProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [asking, setAsking] = useState(false);
  /** The fields that somebody changed. Those that are gone were given up or accepted. */
  const changed = useRef(new Set<Element>());
  /**
   * Whether the press began outside. Otherwise it ends a selection of text, for example. The
   * first press outside of an open menu only closes that.
   */
  const pressedOutside = useRef(false);
  const titleId = useId();

  // A layout effect, because an unmounted dialog must close before it leaves the
  // page: only then does the browser return the focus.
  useLayoutEffect(() => {
    const element = dialog.current;
    if (!open || element === null) {
      return;
    }
    changed.current.clear();
    whileMovingFocus(() => {
      element.showModal();
      element.querySelector<HTMLElement>("[data-autofocus]")?.focus();
    });
    const removeOpenDialog = addOpenDialog(element);
    return () => {
      whileMovingFocus(() => {
        element.close();
      });
      removeOpenDialog();
      setAsking(false); // Whoever opened it can also close it while it asks.
    };
  }, [open]);

  function clickOutside() {
    if (loses !== false && (loses !== undefined || [...changed.current].some((field) => field.isConnected))) {
      setAsking(true);
    } else {
      onClose();
    }
  }

  return (
    <>
      <dialog
        ref={dialog}
        role={role}
        aria-labelledby={titleId}
        className={cx(styles.dialog, wide && styles.wide, bare && styles.bare)}
        onInput={({ target }) => {
          // What somebody looks for is no loss.
          if (target instanceof Element && !bare && target.getAttribute("type") !== "search") {
            changed.current.add(target);
          }
        }}
        onPointerDown={(event) => {
          pressedOutside.current =
            isOutside(event) && event.currentTarget.querySelector('[popover="auto"]:popover-open') === null;
        }}
        onMouseDown={(event) => {
          if (isOutside(event)) {
            event.preventDefault(); // The field keeps the focus, for whoever goes on.
          }
        }}
        onClick={(event) => {
          // Not the second click of a double click on what opened it, and not while something is
          // saved or deleted, because nobody would learn that it failed.
          const isBusy = event.currentTarget.querySelector('button[aria-busy="true"]') !== null;
          if (dismissible && pressedOutside.current && isOutside(event) && event.detail < 2 && !isBusy) {
            clickOutside();
          }
          pressedOutside.current = false;
        }}
        onCancel={(event) => {
          // The event of a file input inside also gets here.
          if (event.target === event.currentTarget) {
            event.preventDefault();
            if (dismissible) {
              onClose();
            }
          }
        }}
        onClose={(event) => {
          // Browsers may close it without asking when Escape is pressed twice.
          if (open && event.target === event.currentTarget && !event.currentTarget.open) {
            // Whoever has unsaved work may ask first, and keeps it open until there is an answer.
            const element = event.currentTarget;
            whileMovingFocus(() => {
              element.showModal();
            });
            if (dismissible) {
              onClose();
            }
          }
        }}
      >
        {open && (
          <>
            <header className={bare ? "visually-hidden" : styles.header}>
              <h2 id={titleId}>{title}</h2>
              {dismissible && !bare && <IconButton icon="close" label="Close" onClick={onClose} />}
            </header>
            <div className={styles.body}>{children}</div>
            {actions !== undefined && <footer className={styles.actions}>{actions}</footer>}
          </>
        )}
      </dialog>
      {open && asking && (
        <ConfirmDialog
          open
          danger
          title={typeof loses === "string" ? "Close this?" : "Close without saving?"}
          confirmLabel="Close anyway"
          onCancel={() => {
            setAsking(false);
          }}
          onConfirm={() => {
            setAsking(false);
            onClose();
          }}
        >
          {loses === undefined || loses === false ? "What you entered will be lost." : loses}
        </ConfirmDialog>
      )}
    </>
  );
}

/** Whether it is on the backdrop, which belongs to the dialog element. */
function isOutside({ target, currentTarget, clientX: x, clientY: y }: MouseEvent<HTMLDialogElement>): boolean {
  const { left, right, top, bottom } = currentTarget.getBoundingClientRect();
  return target === currentTarget && (x < left || x > right || y < top || y > bottom);
}

interface ConfirmDialogProps {
  open: boolean;
  onCancel: () => void;
  onConfirm: () => void;
  title: string;
  /** Names the action, for example "Delete question". */
  confirmLabel: string;
  /** The action cannot be undone. The focus then starts on Cancel. */
  danger?: boolean;
  pending?: boolean;
  error?: string | undefined;
  children: ReactNode;
}

export function ConfirmDialog({
  open,
  onCancel,
  onConfirm,
  title,
  confirmLabel,
  danger = false,
  pending = false,
  error,
  children,
}: ConfirmDialogProps) {
  return (
    <Dialog
      open={open}
      onClose={onCancel}
      title={title}
      loses={false}
      role="alertdialog"
      actions={
        <>
          <Button onClick={onCancel} data-autofocus={danger || undefined}>
            Cancel
          </Button>
          <Button
            variant={danger ? "danger" : "primary"}
            pending={pending}
            onClick={onConfirm}
            data-autofocus={!danger || undefined}
          >
            {confirmLabel}
          </Button>
        </>
      }
    >
      <div>{children}</div>
      <div role="alert">
        {error !== undefined && (
          <p className={formStyles.error}>
            <Icon name="error" size={14} />
            {error}
          </p>
        )}
      </div>
    </Dialog>
  );
}
