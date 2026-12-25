import { createContext } from "react";

/** Prints what the page shows. Undefined where there is nothing to print. */
export const PrintContext = createContext<(() => void) | undefined>(undefined);

/** Whether the page offers paper and pictures. It does not while an administrator sees Plotgres as somebody else. */
export const GivesFilesContext = createContext(true);
