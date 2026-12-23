import type { ComponentProps } from "react";

import styles from "./Button.module.css";
import { cx } from "./cx";
import { Icon, type IconName } from "./Icon";
import { Hint } from "./Kbd";
import { Tooltip } from "./Tooltip";

export interface ButtonProps extends ComponentProps<"button"> {
  variant?: "primary" | "secondary" | "quiet" | "danger";
  icon?: IconName;
  /** The keys that do the same, shown on request: see Hint. */
  keys?: string | undefined;
  /** Shows that the action is running and ignores presses, but keeps the focus. */
  pending?: boolean;
}

/** For links that look like buttons. */
export const buttonClass = (variant: NonNullable<ButtonProps["variant"]>) => cx(styles.button, styles[variant]);

export function Button({
  variant = "secondary",
  icon,
  keys,
  pending = false,
  className,
  onClick,
  children,
  ...props
}: ButtonProps) {
  return (
    <button
      type="button"
      {...props}
      className={cx(styles.button, styles[variant], className)}
      aria-disabled={pending || props["aria-disabled"]}
      aria-busy={pending || undefined}
      onClick={(event) => {
        if (pending) {
          event.preventDefault();
        } else {
          onClick?.(event);
        }
      }}
    >
      {pending ? (
        <span className={styles.working} aria-hidden="true" />
      ) : (
        icon !== undefined && <Icon name={icon} />
      )}
      {children}
      {keys !== undefined && <Hint keys={keys} />}
    </button>
  );
}

export interface IconButtonProps extends Omit<ButtonProps, "children" | "aria-label"> {
  icon: IconName;
  /** Names the action for screen readers and in a tooltip. */
  label: string;
  /** Where the tooltip opens. */
  side?: "bottom" | "right";
}

export function IconButton({ label, variant = "quiet", keys, side = "bottom", className, ...props }: IconButtonProps) {
  return (
    <Tooltip text={label} keys={keys} side={side} repeatsLabel>
      {() => (
        <Button {...props} variant={variant} aria-label={label} className={cx(styles.icon, className)}>
          {keys !== undefined && <Hint keys={keys} quiet />}
        </Button>
      )}
    </Tooltip>
  );
}
