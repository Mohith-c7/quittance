import { Component, type ReactNode } from "react";

import { buttonStyle } from "../ui/Button";
import { AlertIcon } from "../ui/icons";

/** Replaces the application if it fails, instead of leaving an empty page. React logs the error. */
export class ErrorBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  override render() {
    if (!this.state.failed) return this.props.children;
    return (
      <main role="alert" className="q-empty min-h-dvh justify-center">
        <span className="q-empty__icon">
          <AlertIcon className="size-6" />
        </span>
        <h1 className="q-h2">Something went wrong</h1>
        <p className="q-subtle">The page could not be shown. Load it again; the browser console has details.</p>
        <a href="/" className={`${buttonStyle()} mt-2`}>
          Go to the start page
        </a>
      </main>
    );
  }
}
