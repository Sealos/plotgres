export const minPasswordLength = 12;

/** What is wrong with a new password, or undefined. */
export function passwordProblem(password: string): string | undefined {
  if (password === "") {
    return "Choose a password.";
  }
  // The server counts characters too, not UTF-16 units.
  return Array.from(password).length < minPasswordLength
    ? `Use at least ${String(minPasswordLength)} characters.`
    : undefined;
}
