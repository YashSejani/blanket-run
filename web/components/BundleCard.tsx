"use client";

import { useState } from "react";
import { api, bestShelter, timeAgo, usefulCount, type Bundle, type Shelter } from "@/lib/api";
import { Button, Card, ItemChips, type Run } from "./ui";

export function BundleCard({
  bundle,
  shelters,
  volunteer,
  run,
}: {
  bundle: Bundle;
  shelters: Shelter[];
  volunteer: string;
  run: Run;
}) {
  const suggested = bestShelter(bundle.items, shelters);
  const [target, setTarget] = useState<string>("");
  const shelterId = target || suggested?.id || "";
  const shelterName = (id?: string) => shelters.find((s) => s.id === id)?.name ?? id;

  if (bundle.status === "DELIVERED") {
    return (
      <Card className="opacity-60">
        <p className="text-sm font-semibold text-slate-700">Bundle {bundle.id}: delivered ✅</p>
        <p className="text-xs text-slate-500">
          by {bundle.claimedBy} to {shelterName(bundle.shelterId)} · {timeAgo(bundle.deliveredAt)}
        </p>
      </Card>
    );
  }

  if (bundle.status === "CLAIMED") {
    const mine = bundle.claimedBy === volunteer;
    return (
      <Card className={mine ? "border-sky-300 bg-sky-50" : "bg-slate-50"}>
        <div className="flex items-center justify-between">
          <p className="font-semibold text-slate-800">Bundle {bundle.id}</p>
          <span className="rounded-full bg-slate-200 px-2 py-0.5 text-xs font-semibold text-slate-700">
            {mine ? "Claimed by you" : `Claimed by ${bundle.claimedBy}`}
          </span>
        </div>
        <div className="mt-2">
          <ItemChips {...bundle.items} />
        </div>
        <p className="mt-2 text-xs text-slate-500">
          → {shelterName(bundle.shelterId)} · {timeAgo(bundle.claimedAt)}
        </p>
      </Card>
    );
  }

  const target_ = shelters.find((s) => s.id === shelterId);
  const useful = target_ ? usefulCount(bundle.items, target_.needs) : 0;
  const total = bundle.items.blankets + bundle.items.jackets;

  return (
    <Card>
      <div className="flex items-center justify-between">
        <p className="font-semibold text-slate-800">Bundle {bundle.id}</p>
        <span className="rounded-full bg-emerald-100 px-2 py-0.5 text-xs font-semibold text-emerald-800">Available</span>
      </div>
      <div className="mt-2">
        <ItemChips {...bundle.items} />
      </div>
      <label className="mt-3 block text-xs font-medium text-slate-600" htmlFor={`target-${bundle.id}`}>
        Deliver to
      </label>
      <div className="mt-1 flex gap-2">
        <select
          id={`target-${bundle.id}`}
          value={shelterId}
          onChange={(e) => setTarget(e.target.value)}
          className="min-w-0 flex-1 rounded-lg border border-slate-300 bg-white px-2 py-2 text-sm"
        >
          {shelters.map((s) => (
            <option key={s.id} value={s.id}>
              {s.name}
              {s.id === suggested?.id ? " (best match)" : ""}
            </option>
          ))}
        </select>
        <Button
          disabled={!volunteer || !shelterId}
          title={volunteer ? undefined : "Pick your name at the top first"}
          onClick={() =>
            run(
              () => api.claim(bundle.id, volunteer, shelterId, bundle.version),
              `You claimed bundle ${bundle.id}. Pick it up and head to ${shelterName(shelterId)}.`,
            )
          }
        >
          Claim
        </Button>
      </div>
      {target_ && (
        <p className={`mt-1.5 text-xs ${useful ? "text-slate-500" : "text-amber-700"}`}>
          {useful
            ? `${useful} of ${total} items are still needed there.`
            : "That shelter doesn't need anything in this bundle right now."}
        </p>
      )}
    </Card>
  );
}
