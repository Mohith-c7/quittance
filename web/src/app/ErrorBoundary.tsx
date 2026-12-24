import { Component, type ReactNode } from "react";

import { buttonStyle } from "../ui/Button";

/** Replaces the application if it fails, instead of leaving an empty page. React logs the error. */
export class ErrorBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  override render() {
    if (!this.state.failed) return this.props.children;
    return (
      <main role="alert" className="mx-auto max-w-guest-page px-gutter py-16">
        <h1>Something went wrong</h1>
        <p className="mt-2">The page could not be shown. Load it again; the browser console has details.</p>
        <a href="/" className={`${buttonStyle()} mt-4`}>
          Go to the start page
        </a>
      </main>
    );
  }
}
