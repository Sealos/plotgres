/** The object with a setting, or without it if there is none. */
export function withOptional<T extends object, Key extends keyof T>(object: T, key: Key, value: T[Key] | undefined): T {
  return (
    value === undefined
      ? Object.fromEntries(Object.entries(object).filter(([other]) => other !== key))
      : { ...object, [key]: value }
  ) as T;
}
