"use client";

import { api, bestShelter, describeItems, timeAgo, usefulCount, type Bundle, type Shelter } from "@/lib/api";
import { Button, Card, ItemChips, type Run } from "./ui";

/**
 * One of the volunteer's own claims. If the target shelter changed its needs
 * since the claim (needsVersion moved past needsVersionSeen), it shows a
 * "needs changed" banner and asks the volunteer to choose what to do.
 */
export function ClaimCard({
  bundle,
  shelters,
  pointName,
  volunteer,
  run,
}: {
  bundle: Bundle;
  shelters: Shelter[];
  pointName: string;
  volunteer: string;
  run: Run;
}) {
  const shelter = shelters.find((s) => s.id === bundle.shelterId);
  if (!shelter) return null;

  const seen = bundle.needsVersionSeen ?? shelter.needsVersion;
  const changed = shelter.needsVersion !== seen;
  const useful = usefulCount(bundle.items, shelter.needs);
  const alternative = bestShelter(bundle.items, shelters, shelter.id);
  const altUseful = alternative ? usefulCount(bundle.items, alternative.needs) : 0;

  const deliver = (ack: number) =>
    run(() => api.deliver(bundle.id, volunteer, ack), `Delivered bundle ${bundle.id} to ${shelter.name}. Thank you! 🙏`);
  const release = () =>
    run(() => api.release(bundle.id, volunteer), `Released bundle ${bundle.id}. Another volunteer can take it now.`);

  return (
    <Card className={changed ? "border-amber-400 ring-2 ring-amber-200" : "border-sky-300"}>
      <div className="flex items-center justify-between">
        <p className="font-semibold text-slate-800">Bundle {bundle.id}</p>
        <span className="text-xs text-slate-500">claimed {timeAgo(bundle.claimedAt)}</span>
      </div>
      <div className="mt-2">
        <ItemChips {...bundle.items} />
      </div>
      <p className="mt-2 text-sm text-slate-700">
        Pick up at <b>{pointName}</b> → deliver to <b>{shelter.name}</b>
      </p>

      {changed ? (
        <div className="mt-3 rounded-xl bg-amber-50 p-3 text-sm text-amber-900" role="alert">
          <p className="font-semibold">⚠️ {shelter.name} changed its needs while you were on the way</p>
          <p className="mt-1">
            It now needs {describeItems(shelter.needs)}.{" "}
            {useful === 0
              ? "Nothing in your bundle is needed there any more."
              : `${useful} of your items are still useful there.`}
          </p>
          <div className="mt-3 flex flex-wrap gap-2">
            {alternative && altUseful > useful && (
              <Button
                tone="warn"
                onClick={() =>
                  run(
                    () => api.retarget(bundle.id, volunteer, alternative.id),
                    `Rerouted bundle ${bundle.id} to ${alternative.name}.`,
                  )
                }
              >
                Take it to {alternative.name} instead ({altUseful} needed)
              </Button>
            )}
            <Button tone="secondary" onClick={() => deliver(shelter.needsVersion)}>
              Deliver here anyway
            </Button>
            <Button tone="danger" onClick={release}>
              Release bundle
            </Button>
          </div>
        </div>
      ) : (
        <div className="mt-3 flex flex-wrap gap-2">
          <Button onClick={() => deliver(seen)}>Mark delivered</Button>
          <Button tone="danger" onClick={release}>
            Release
          </Button>
        </div>
      )}
    </Card>
  );
}
