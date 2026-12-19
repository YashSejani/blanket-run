// Typed client for the Blanket Run API. Every mutation sends an Idempotency-Key
// so a retried request can never double-claim or double-deliver.

export const API_URL = (process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080").replace(/\/$/, "");

export type Items = { blankets: number; jackets: number };
export type Status = "AVAILABLE" | "CLAIMED" | "DELIVERED";

export type Point = { id: string; name: string; area: string };

export type Shelter = {
  id: string;
  name: string;
  area: string;
  needs: Items;
  needsVersion: number;
  updatedAt: string;
};

export type Bundle = {
  id: string;
  pointId: string;
  items: Items;
  status: Status;
  claimedBy?: string;
  shelterId?: string;
  claimedAt?: string;
  deliveredAt?: string;
  needsVersionSeen?: number;
  version: number;
};

export type State = { points: Point[]; bundles: Bundle[]; shelters: Shelter[] };
export type Delivery = { bundle: Bundle; shelter: Shelter };

export type ErrorCode =
  | "ALREADY_CLAIMED"
  | "NOT_CLAIM_OWNER"
  | "NEEDS_CHANGED"
  | "STALE_VERSION"
  | "IDEMPOTENCY_KEY_REUSED"
  | "NOT_FOUND"
  | "BUSY"
  | "BAD_REQUEST"
  | "INTERNAL"
  | "NETWORK";

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: ErrorCode,
    message: string,
    public details?: Record<string, unknown>,
  ) {
    super(message);
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (method === "POST") headers["Idempotency-Key"] = crypto.randomUUID();

  let res: Response;
  try {
    res = await fetch(`${API_URL}${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      cache: "no-store",
    });
  } catch {
    throw new ApiError(0, "NETWORK", "Can't reach the server. Check your connection and try again.");
  }

  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(res.status, data.code ?? "INTERNAL", data.message ?? "Something went wrong.", data.details);
  }
  return data as T;
}

export const api = {
  state: () => request<State>("GET", "/state"),
  claim: (bundleId: string, volunteer: string, shelterId: string, expectedVersion: number) =>
    request<Bundle>("POST", `/bundles/${bundleId}/claim`, { volunteer, shelterId, expectedVersion }),
  release: (bundleId: string, volunteer: string) =>
    request<Bundle>("POST", `/bundles/${bundleId}/release`, { volunteer }),
  deliver: (bundleId: string, volunteer: string, ackNeedsVersion: number) =>
    request<Delivery>("POST", `/bundles/${bundleId}/deliver`, { volunteer, ackNeedsVersion }),
  retarget: (bundleId: string, volunteer: string, shelterId: string) =>
    request<Bundle>("POST", `/bundles/${bundleId}/retarget`, { volunteer, shelterId }),
  updateNeeds: (shelterId: string, needs: Items, expectedVersion: number) =>
    request<Shelter>("PUT", `/shelters/${shelterId}/needs`, { needs, expectedVersion }),
};

// ---- helpers shared by components ----

export const describeItems = (i: Items) => {
  const parts = [];
  if (i.blankets) parts.push(`${i.blankets} blanket${i.blankets === 1 ? "" : "s"}`);
  if (i.jackets) parts.push(`${i.jackets} jacket${i.jackets === 1 ? "" : "s"}`);
  return parts.length ? parts.join(" + ") : "nothing";
};

/** How many items in the bundle the shelter actually needs right now. */
export const usefulCount = (b: Items, need: Items) =>
  Math.min(b.blankets, need.blankets) + Math.min(b.jackets, need.jackets);

const totalNeed = (s: Shelter) => s.needs.blankets + s.needs.jackets;

/**
 * The shelter that would use the most of this bundle (ties go to the shelter
 * with the larger unmet need), optionally excluding one.
 */
export function bestShelter(items: Items, shelters: Shelter[], exclude?: string): Shelter | undefined {
  const score = (s: Shelter) => [usefulCount(items, s.needs), totalNeed(s)] as const;
  return shelters
    .filter((s) => s.id !== exclude)
    .reduce<Shelter | undefined>((best, s) => {
      if (!best) return s;
      const [u, t] = score(s);
      const [bu, bt] = score(best);
      return u > bu || (u === bu && t > bt) ? s : best;
    }, undefined);
}

export function timeAgo(iso?: string): string {
  if (!iso) return "";
  const s = Math.max(0, Math.round((Date.now() - Date.parse(iso)) / 1000));
  if (s < 60) return `${s}s ago`;
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  return `${Math.round(s / 3600)} h ago`;
}
