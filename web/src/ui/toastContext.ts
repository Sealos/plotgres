import { createContext, use } from "react";

export interface ToastOptions {
  /** For an error that the screen also shows in another way: it disappears like a success. */
  passes?: boolean;
  /** Something to do about it, such as undoing it. There has to be another way too, because the message goes away. */
  action?: { label: string; onSelect: () => void } | undefined;
}

export type ShowToast = (tone: "success" | "error", message: string, options?: ToastOptions) => void;

export const ToastContext = createContext<ShowToast | undefined>(undefined);

/**
 * Reports the outcome of an action that leaves no other trace on the screen.
 * Successes disappear by themselves, errors stay until they are dismissed. The same message is there only once.
 */
export function useToast(): ShowToast {
  const show = use(ToastContext);
  if (show === undefined) {
    throw new Error("useToast needs a ToastProvider above it");
  }
  return show;
}
