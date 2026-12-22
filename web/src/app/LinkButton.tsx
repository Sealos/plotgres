import { Link, type LinkProps } from "react-router";

import { buttonClass, Icon, type IconName } from "../ui";

/** Goes somewhere, and looks like a button. */
export function LinkButton({
  variant = "secondary",
  icon,
  children,
  ...props
}: Omit<LinkProps, "className"> & { variant?: "primary" | "secondary" | "quiet"; icon?: IconName }) {
  return (
    <Link {...props} className={buttonClass(variant)}>
      {icon !== undefined && <Icon name={icon} />}
      {children}
    </Link>
  );
}
