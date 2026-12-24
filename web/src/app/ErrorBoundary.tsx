import { Component, type ReactNode } from "react";

/** Replaces the application if it fails, instead of leaving an empty page. React logs the error. */
export class ErrorBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  override render() {
    if (!this.state.failed) return this.props.children;
    return (
      <main role="alert" className="mx-auto max-w-md px-4 py-16 text-slate-900">
        <h1 className="text-xl font-semibold tracking-tight">Something went wrong</h1>
        <p className="mt-2 text-sm">The page could not be shown. Load it again; the browser console has details.</p>
        <a href="/" className="focus-ring mt-4 inline-block text-sm font-medium text-accent-700 underline">
          Go to the home page
        </a>
      </main>
    );
  }
}
