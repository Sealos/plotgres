import { Component, type ReactNode } from "react";

import { ErrorState } from "./states";

interface ErrorBoundaryProps {
  /** What is missing from the page, for example "The chart cannot be shown". */
  title: string;
  /** Tries again when this changes, because other content may work. */
  resetKey?: unknown;
  children: ReactNode;
}

interface ErrorBoundaryState {
  failed: boolean;
  resetKey: unknown;
}

/** Keeps a failure while rendering, such as an unexpected value, to one part of the page. */
export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
  override state: ErrorBoundaryState = { failed: false, resetKey: this.props.resetKey };

  static getDerivedStateFromError(): Partial<ErrorBoundaryState> {
    return { failed: true };
  }

  static getDerivedStateFromProps(
    { resetKey }: ErrorBoundaryProps,
    state: ErrorBoundaryState,
  ): Partial<ErrorBoundaryState> | null {
    return Object.is(resetKey, state.resetKey) ? null : { failed: false, resetKey };
  }

  override render() {
    return this.state.failed ? (
      <ErrorState title={this.props.title}>
        This is a problem in Plotgres, not in your data. Reload the page to try again.
      </ErrorState>
    ) : (
      this.props.children
    );
  }
}
