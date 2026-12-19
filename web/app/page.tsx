"use client";

import { useCallback, useMemo, useRef, useState } from "react";
import { ApiError, type ErrorCode } from "@/lib/api";
import { useBoard, useVolunteer } from "@/lib/useBoard";
import { BundleCard } from "@/components/BundleCard";
import { ClaimCard } from "@/components/ClaimCard";
import { RaceDemo } from "@/components/RaceDemo";
import { ShelterCard } from "@/components/ShelterCard";
import { Column, Empty, Toasts, type Run, type Toast } from "@/components/ui";

const VOLUNTEERS = ["Asha", "Ravi", "Meera", "Kabir"];

const ERROR_TITLES: Partial<Record<ErrorCode, string>> = {
  ALREADY_CLAIMED: "Too late! Someone got there first",
  NEEDS_CHANGED: "This shelter's needs just changed",
  STALE_VERSION: "This changed while you were looking",
  NOT_CLAIM_OWNER: "That isn't your claim",
  BUSY: "Busy right now",
  NETWORK: "You're offline",
};

export default function Home() {
  const { state, error, lastSync, refresh } = useBoard();
  const [volunteer, setVolunteer] = useVolunteer();
  const [toasts, setToasts] = useState<Toast[]>([]);
  const nextId = useRef(1);

  const push = useCallback((t: Omit<Toast, "id">) => {
    const id = nextId.current++;
    setToasts((ts) => [...ts.slice(-3), { ...t, id }]);
    setTimeout(() => setToasts((ts) => ts.filter((x) => x.id !== id)), 6000);
  }, []);

  const run: Run = useCallback(
    async (fn, success) => {
      try {
        await fn();
        push({ tone: "ok", title: success });
        return true;
      } catch (e) {
        const err = e instanceof ApiError ? e : new ApiError(0, "INTERNAL", "Something went wrong.");
        push({ tone: err.status === 409 ? "warn" : "error", title: ERROR_TITLES[err.code] ?? "Couldn't do that", body: err.message });
        return false;
      } finally {
        void refresh();
      }
    },
    [push, refresh],
  );

  const view = useMemo(() => {
    if (!state) return null;
    const mine = state.bundles.filter((b) => b.status === "CLAIMED" && b.claimedBy === volunteer);
    const pointName = (id: string) => state.points.find((p) => p.id === id)?.name ?? id;
    const availableCount = state.bundles.filter((b) => b.status === "AVAILABLE").length;
    return { mine, pointName, availableCount };
  }, [state, volunteer]);

  return (
    <div className="min-h-screen bg-gradient-to-b from-sky-50 to-slate-100">
      <header className="border-b border-slate-200 bg-white/80 backdrop-blur">
        <div className="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-3 px-4 py-3">
          <div>
            <h1 className="text-2xl font-black tracking-tight text-slate-900">❄️ Blanket Run</h1>
            <p className="text-sm text-slate-500">Delhi winter relief · get donated blankets to the shelters that need them</p>
          </div>
          <div className="flex items-center gap-3">
            <span className="hidden text-xs text-slate-500 sm:inline" title="The board refreshes every 3 seconds">
              {error ? `⚠️ ${error}` : lastSync ? "● Live" : "Connecting…"}
            </span>
            <label className="flex items-center gap-2 text-sm font-medium text-slate-700">
              I am
              <select
                value={volunteer}
                onChange={(e) => setVolunteer(e.target.value)}
                className="rounded-lg border border-slate-300 bg-white px-2 py-1.5"
              >
                <option value="">Choose your name…</option>
                {VOLUNTEERS.map((v) => (
                  <option key={v}>{v}</option>
                ))}
              </select>
            </label>
          </div>
        </div>
      </header>

      <main className="mx-auto flex max-w-7xl flex-col gap-5 px-4 py-5">
        <ol className="grid gap-2 rounded-2xl bg-white p-3 text-sm text-slate-700 shadow-sm sm:grid-cols-3">
          <li>
            <b>1. Pick a bundle</b> at a drop point and claim it for a shelter. Nobody else can take it.
          </li>
          <li>
            <b>2. Check the shelter&apos;s needs.</b> Coordinators update them live; you&apos;ll be warned if they change.
          </li>
          <li>
            <b>3. Deliver</b> and mark it done. The shelter&apos;s needs go down for everyone.
          </li>
        </ol>

        {!volunteer && (
          <p className="rounded-xl bg-sky-600 px-4 py-3 text-sm font-medium text-white">
            👋 Choose your name at the top right to start claiming bundles.
          </p>
        )}

        {!state || !view ? (
          <Empty>{error ?? "Loading the board…"}</Empty>
        ) : (
          <>
            <RaceDemo bundles={state.bundles} shelters={state.shelters} onDone={refresh} />

            <div className="grid gap-6 lg:grid-cols-3">
              <Column step={1} title="Drop points" hint={`${view.availableCount} bundles waiting for a volunteer`}>
                {state.points.map((p) => {
                  const bundles = state.bundles
                    .filter((b) => b.pointId === p.id)
                    .sort((a, b) => a.id.localeCompare(b.id, undefined, { numeric: true }));
                  return (
                    <div key={p.id} className="flex flex-col gap-2">
                      <h3 className="text-sm font-semibold text-slate-700">
                        📍 {p.name} <span className="font-normal text-slate-500">· {p.area}</span>
                      </h3>
                      {bundles.length === 0 ? (
                        <Empty>Nothing here yet.</Empty>
                      ) : (
                        bundles.map((b) => (
                          <BundleCard key={b.id} bundle={b} shelters={state.shelters} volunteer={volunteer} run={run} />
                        ))
                      )}
                    </div>
                  );
                })}
              </Column>

              <Column step={2} title="Shelters" hint="What each night shelter still needs tonight">
                {state.shelters.map((s) => (
                  <ShelterCard
                    key={s.id}
                    shelter={s}
                    incoming={state.bundles.filter((b) => b.status === "CLAIMED" && b.shelterId === s.id)}
                    run={run}
                  />
                ))}
              </Column>

              <Column
                step={3}
                title={volunteer ? `${volunteer}'s deliveries` : "Your deliveries"}
                hint="Bundles you've claimed and still need to drop off"
              >
                {view.mine.length === 0 ? (
                  <Empty>
                    {volunteer ? "No active claims. Claim a bundle from a drop point." : "Choose your name to see your claims."}
                  </Empty>
                ) : (
                  view.mine.map((b) => (
                    <ClaimCard
                      key={b.id}
                      bundle={b}
                      shelters={state.shelters}
                      pointName={view.pointName(b.pointId)}
                      volunteer={volunteer}
                      run={run}
                    />
                  ))
                )}
              </Column>
            </div>
          </>
        )}

        <footer className="pb-6 pt-2 text-center text-xs text-slate-500">
          Built on AWS: Amplify · API Gateway · Lambda (Go) · DynamoDB
        </footer>
      </main>

      <Toasts toasts={toasts} dismiss={(id) => setToasts((ts) => ts.filter((t) => t.id !== id))} />
    </div>
  );
}
