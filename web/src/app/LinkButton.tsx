import { Link, type LinkProps } from "react-router";

import { buttonClass, Icon, type IconName, Kbd } from "../ui";

/** Goes somewhere, and looks like a button. */
export function LinkButton({
  variant = "secondary",
  icon,
  keys,
  children,
  ...props
}: Omit<LinkProps, "className"> & { variant?: "primary" | "secondary" | "quiet"; icon?: IconName; keys?: string }) {
  return (
    <Link {...props} className={buttonClass(variant)}>
      {icon !== undefined && <Icon name={icon} />}
      {children}
      {keys !== undefined && <Kbd keys={keys} />}
    </Link>
  );
}
