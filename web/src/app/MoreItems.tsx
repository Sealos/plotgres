import { Button, ErrorState, LoadingState } from "../ui";
import type { Pages } from "./pages";
import styles from "./PagedView.module.css";

/** What stands below a list that comes in pages: the rest of it, or why that could not be loaded. A list that is complete has nothing there. */
export function MoreItems({
  list: { items, onMore, loading, error, reload },
  failed,
}: {
  list: Omit<Pages<unknown>, "items"> & { items: readonly unknown[] | undefined };
  failed: string;
}) {
  if (error !== undefined) {
    return (
      <ErrorState
        title={failed}
        requestId={error.requestId}
        action={<Button onClick={onMore ?? reload}>Try again</Button>}
      >
        {error.message}
      </ErrorState>
    );
  }
  if (items === undefined) {
    return <LoadingState>Loading the list</LoadingState>;
  }
  // It loads by itself when somebody scrolls there. The button is for everybody else.
  return (
    onMore !== undefined && (
      <div className={styles.end}>
        <Button pending={loading} onClick={onMore}>
          Load more
        </Button>
      </div>
    )
  );
}
