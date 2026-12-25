import { use } from "react";

import { MenuItem } from "../ui";
import { PrintContext } from "./context";

/** For the menu of a question. It is absent while the question has nothing to print. */
export function PrintItem() {
  const print = use(PrintContext);
  return print === undefined ? null : <MenuItem onSelect={print}>Print or save as PDF</MenuItem>;
}
