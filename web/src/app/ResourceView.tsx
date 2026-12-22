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
  /** Where to go from something that does not exist. */
  back?: { to: string; label: string };
  children: (data: T) => ReactNode;
}

/** What is shown while something loads, if it cannot be loaded, and then the thing itself. */
export function ResourceView<T>({ resource, loading, failed, back, children }: ResourceViewProps<T>) {
  const { data, error, reload } = resource;
  const missing = error?.status === 404;
  if (data !== undefined && !missing) {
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
    return <LoadingState>{loading}</LoadingState>;
  }
  return (
    <ErrorState
      title={missing ? "Not found" : failed}
      requestId={missing ? undefined : error.requestId}
      action={
        <>
          {!missing && <Button onClick={reload}>Try again</Button>}
          {back !== undefined && <LinkButton to={back.to}>{back.label}</LinkButton>}
        </>
      }
    >
      {error.message}
    </ErrorState>
  );
}
