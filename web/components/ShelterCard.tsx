"use client";

import { useState } from "react";
import { api, describeItems, timeAgo, type Bundle, type Shelter } from "@/lib/api";
import { Button, Card, ItemChips, type Run } from "./ui";

export function ShelterCard({ shelter, incoming, run }: { shelter: Shelter; incoming: Bundle[]; run: Run }) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(shelter.needs);
  const covered = shelter.needs.blankets === 0 && shelter.needs.jackets === 0;

  const startEdit = () => {
    setDraft(shelter.needs);
    setEditing(true);
  };

  const save = async () => {
    const ok = await run(
      () => api.updateNeeds(shelter.id, draft, shelter.needsVersion),
      `${shelter.name} now needs ${describeItems(draft)}. Volunteers on the way will be told.`,
    );
    if (ok) setEditing(false);
  };

  return (
    <Card>
      <div className="flex items-start justify-between gap-2">
        <div>
          <p className="font-semibold text-slate-800">{shelter.name}</p>
          <p className="text-xs text-slate-500">
            {shelter.area} · updated {timeAgo(shelter.updatedAt)}
          </p>
        </div>
        {!editing && (
          <Button tone="secondary" onClick={startEdit}>
            Update needs
          </Button>
        )}
      </div>

      {editing ? (
        <div className="mt-3 rounded-xl bg-slate-50 p-3">
          <p className="text-xs font-medium text-slate-600">Shelter coordinator: what do you still need?</p>
          <div className="mt-2 grid grid-cols-2 gap-2">
            {(["blankets", "jackets"] as const).map((k) => (
              <label key={k} className="text-sm capitalize text-slate-700">
                {k}
                <input
                  type="number"
                  min={0}
                  value={draft[k]}
                  onChange={(e) => setDraft({ ...draft, [k]: Math.max(0, Number(e.target.value) || 0) })}
                  className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-2 py-1.5"
                />
              </label>
            ))}
          </div>
          <div className="mt-3 flex gap-2">
            <Button onClick={save}>Save</Button>
            <Button tone="secondary" onClick={() => setEditing(false)}>
              Cancel
            </Button>
          </div>
        </div>
      ) : (
        <div className="mt-3">
          {covered ? (
            <p className="text-sm font-medium text-emerald-700">✅ All covered for tonight</p>
          ) : (
            <>
              <p className="mb-1 text-xs font-medium uppercase tracking-wide text-slate-500">Still needs</p>
              <ItemChips {...shelter.needs} />
            </>
          )}
        </div>
      )}

      {incoming.length > 0 && (
        <ul className="mt-3 space-y-1 border-t border-slate-100 pt-2 text-xs text-slate-600">
          {incoming.map((b) => (
            <li key={b.id}>
              🚶 {b.claimedBy} is bringing bundle {b.id} ({describeItems(b.items)})
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
