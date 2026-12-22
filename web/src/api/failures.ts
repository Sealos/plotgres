import type { FormErrors } from "../ui";
import { ApiError } from "./errors";

/** Any error as one that can be shown. What is not an answer of the API is a mistake in this app. */
export function toApiError(error: unknown): ApiError {
  if (error instanceof ApiError) {
    return error;
  }
  console.error(error);
  return new ApiError("page_error", "Something went wrong in this page. Reload it to try again.", { cause: error });
}

/** In one sentence, for places without room for more. */
export function describeError(error: unknown): string {
  const { message, requestId, status = 0 } = toApiError(error);
  return status >= 500 && requestId !== undefined ? `${message} Request ${requestId}.` : message;
}

/** Puts an answer at the field it is about, if `fields` has its code, otherwise above the form. */
export function toFormErrors(error: unknown, fields: Readonly<Record<string, string>> = {}): FormErrors {
  const { code } = toApiError(error);
  const field = Object.hasOwn(fields, code) ? fields[code] : undefined;
  const message = describeError(error);
  return field === undefined ? { form: message } : { fields: { [field]: message } };
}
