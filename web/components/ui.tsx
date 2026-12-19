"use client";

import type { ReactNode } from "react";

export type Toast = { id: number; tone: "ok" | "error" | "warn"; title: string; body?: string };

/** Runs an API action, shows the outcome as a toast and refreshes the board. Returns true on success. */
export type Run = (fn: () => Promise<unknown>, success: string) => Promise<boolean>;

export function Toasts({ toasts, dismiss }: { toasts: Toast[]; dismiss: (id: number) => void }) {
  const tones = {
    ok: "border-emerald-300 bg-emerald-50 text-emerald-900",
    warn: "border-amber-300 bg-amber-50 text-amber-900",
    error: "border-rose-300 bg-rose-50 text-rose-900",
  };
  return (
    <div className="fixed bottom-4 right-4 z-50 flex w-[min(24rem,calc(100vw-2rem))] flex-col gap-2" aria-live="polite">
      {toasts.map((t) => (
        <button
          key={t.id}
          onClick={() => dismiss(t.id)}
          className={`rounded-xl border px-4 py-3 text-left shadow-lg ${tones[t.tone]}`}
        >
          <p className="font-semibold">{t.title}</p>
          {t.body && <p className="mt-0.5 text-sm opacity-90">{t.body}</p>}
        </button>
      ))}
    </div>
  );
}

export function Column({ step, title, hint, children }: { step: number; title: string; hint: string; children: ReactNode }) {
  return (
    <section className="flex min-w-0 flex-col gap-3">
      <header>
        <h2 className="flex items-center gap-2 text-lg font-bold text-slate-900">
          <span className="flex h-7 w-7 items-center justify-center rounded-full bg-sky-600 text-sm text-white">{step}</span>
          {title}
        </h2>
        <p className="mt-0.5 text-sm text-slate-500">{hint}</p>
      </header>
      {children}
    </section>
  );
}

export function Card({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <div className={`rounded-2xl border border-slate-200 bg-white p-4 shadow-sm ${className}`}>{children}</div>;
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="rounded-2xl border border-dashed border-slate-300 p-4 text-sm text-slate-500">{children}</p>;
}

export function Button({
  children,
  onClick,
  tone = "primary",
  disabled,
  title,
}: {
  children: ReactNode;
  onClick: () => void;
  tone?: "primary" | "secondary" | "danger" | "warn";
  disabled?: boolean;
  title?: string;
}) {
  const tones = {
    primary: "bg-sky-600 text-white hover:bg-sky-700",
    secondary: "bg-slate-100 text-slate-800 hover:bg-slate-200",
    danger: "bg-white text-rose-700 ring-1 ring-rose-200 hover:bg-rose-50",
    warn: "bg-amber-500 text-white hover:bg-amber-600",
  };
  return (
    <button
      type="button"
      title={title}
      onClick={onClick}
      disabled={disabled}
      className={`rounded-lg px-3 py-2 text-sm font-semibold transition disabled:cursor-not-allowed disabled:opacity-50 ${tones[tone]}`}
    >
      {children}
    </button>
  );
}

export function ItemChips({ blankets, jackets }: { blankets: number; jackets: number }) {
  return (
    <div className="flex flex-wrap gap-1.5 text-sm">
      <span className="rounded-md bg-amber-100 px-2 py-0.5 font-medium text-amber-900">🛏️ {blankets} blankets</span>
      <span className="rounded-md bg-indigo-100 px-2 py-0.5 font-medium text-indigo-900">🧥 {jackets} jackets</span>
    </div>
  );
}
