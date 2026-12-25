import { createContext } from "react";

/** Prints what the page shows. Undefined where there is nothing to print. */
export const PrintContext = createContext<(() => void) | undefined>(undefined);
