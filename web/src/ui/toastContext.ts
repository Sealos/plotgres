import { createContext, use } from "react";

export type ShowToast = (tone: "success" | "error", message: string) => void;

export const ToastContext = createContext<ShowToast | undefined>(undefined);

/**
 * Reports the outcome of an action that leaves no other trace on the screen.
 * Successes disappear by themselves, errors stay until they are dismissed.
 * An open dialog blocks everything outside it, so show its errors inside it.
 */
export function useToast(): ShowToast {
  const show = use(ToastContext);
  if (show === undefined) {
    throw new Error("useToast needs a ToastProvider above it");
  }
  return show;
}
