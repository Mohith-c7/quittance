import { ServerStatus } from "./system/ServerStatus";

export function App() {
  return (
    <div className="min-h-screen bg-slate-50 text-slate-900">
      <header className="border-b border-slate-200 bg-white">
        <div className="mx-auto max-w-3xl px-4 py-4 sm:px-6">
          <p className="text-lg font-semibold tracking-tight">Quittance</p>
          <p className="text-sm text-slate-600">Evidence-first exposure closure</p>
        </div>
      </header>
      <main className="mx-auto max-w-3xl px-4 py-8 sm:px-6">
        <ServerStatus />
      </main>
    </div>
  );
}
