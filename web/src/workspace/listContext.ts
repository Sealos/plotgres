import { createContext, type ReactNode } from "react";

/** All questions, for the pane at the side of a question. Absent outside of the shell. */
export const WorkspaceListContext = createContext<ReactNode>(undefined);
