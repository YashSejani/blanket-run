"use client";

import { useState } from "react";
import { api, ApiError, bestShelter, type Bundle, type Shelter } from "@/lib/api";
import { Button } from "./ui";

type Outcome = { who: string; ok: boolean; text: string };

const RACERS = ["Asha", "Ravi"];

/**
 * Fires two claims for the same bundle at the same instant, from two different
 * volunteers, to show that exactly one wins and the other is told who did.
 */
export function RaceDemo({ bundles, shelters, onDone }: { bundles: Bundle[]; shelters: Shelter[]; onDone: () => void }) {
  const available = bundles.filter((b) => b.status === "AVAILABLE");
  const [picked, setPicked] = useState("");
  const [outcomes, setOutcomes] = useState<Outcome[] | null>(null);
  const [busy, setBusy] = useState(false);

  const bundle = available.find((b) => b.id === picked) ?? available[0];

  const race = async () => {
    if (!bundle) return;
    const shelter = bestShelter(bundle.items, shelters);
    if (!shelter) return;
    setBusy(true);
    setOutcomes(null);
    const results = await Promise.allSettled(
      RACERS.map((who) => api.claim(bundle.id, who, shelter.id, bundle.version)),
    );
    setOutcomes(
      results.map((r, i) =>
        r.status === "fulfilled"
          ? { who: RACERS[i], ok: true, text: `Got bundle ${bundle.id}` }
          : {
              who: RACERS[i],
              ok: false,
              text: r.reason instanceof ApiError ? `${r.reason.code}: ${r.reason.message}` : "Request failed",
            },
      ),
    );
    setBusy(false);
    onDone();
  };

  return (
    <section className="rounded-2xl border border-slate-700 bg-slate-900 p-4 text-slate-100">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="font-bold">⚡ Race demo: two volunteers, one bundle</h2>
          <p className="text-sm text-slate-400">
            Sends Asha&apos;s and Ravi&apos;s claims at the same instant. DynamoDB lets exactly one through.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <select
            aria-label="Bundle to race for"
            value={bundle?.id ?? ""}
            onChange={(e) => setPicked(e.target.value)}
            className="rounded-lg border border-slate-600 bg-slate-800 px-2 py-2 text-sm"
          >
            {available.map((b) => (
              <option key={b.id} value={b.id}>
                Bundle {b.id}
              </option>
            ))}
          </select>
          <Button tone="warn" onClick={race} disabled={!bundle || busy}>
            {busy ? "Racing…" : "Race!"}
          </Button>
        </div>
      </div>
      {!bundle && <p className="mt-3 text-sm text-slate-400">No available bundles left to race for.</p>}
      {outcomes && (
        <div className="mt-3 grid gap-2 sm:grid-cols-2">
          {outcomes.map((o) => (
            <div
              key={o.who}
              className={`rounded-xl px-3 py-2 text-sm ${o.ok ? "bg-emerald-500/20 text-emerald-200" : "bg-rose-500/20 text-rose-200"}`}
            >
              <span className="font-semibold">
                {o.ok ? "✅" : "❌"} {o.who}
              </span>
              : {o.text}
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
