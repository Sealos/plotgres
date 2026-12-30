import type { ReactNode } from "react";

import type { Resource } from "../api/useResource";
import { Button, ErrorState, LoadingState } from "../ui";
import { LinkButton } from "./LinkButton";

interface ResourceViewProps<T> {
  resource: Resource<T>;
  /** Such as "Loading the dashboards". */
  loading: string;
  /** Such as "The dashboards could not be loaded". */
  failed: string;
  /** Its outline, for a page that is not a list. */
  skeleton?: ReactNode;
  /** Where to go from something that does not exist. */
  back?: { to: string; label: string };
  /** Shown below the message about something that does not exist. */
  missing?: ReactNode;
  children: (data: T) => ReactNode;
}

/** What is shown while something loads, if it cannot be loaded, and then the thing itself. */
export function ResourceView<T>({
  resource,
  loading,
  failed,
  skeleton,
  back,
  missing,
  children,
}: ResourceViewProps<T>) {
  const { data, error, reload } = resource;
  const notFound = error?.status === 404;
  if (data !== undefined && !notFound) {
    return (
      <>
        {error !== undefined && (
          <ErrorState title={failed} requestId={error.requestId} action={<Button onClick={reload}>Try again</Button>}>
            {error.message}
          </ErrorState>
        )}
        {children(data)}
      </>
    );
  }
  if (error === undefined) {
    return skeleton === undefined ? (
      <LoadingState>{loading}</LoadingState>
    ) : (
      <div role="status" style={{ height: "100%" }}>
        <span className="visually-hidden">{loading}</span>
        {skeleton}
      </div>
    );
  }
  return (
    <>
      <ErrorState
        title={notFound ? "Not found" : failed}
        requestId={notFound ? undefined : error.requestId}
        action={
          <>
            {!notFound && <Button onClick={reload}>Try again</Button>}
            {back !== undefined && <LinkButton to={back.to}>{back.label}</LinkButton>}
          </>
        }
      >
        {error.message}
      </ErrorState>
      {notFound && missing}
    </>
  );
}
