# Blanket Run

Solo entry for **WINTER HACKS** (WeMakeDevs x AWS Builder Center). **Hard deadline: Sun Dec 20 2026, 23:59 IST.** Aim to submit by 23:00.
What to submit: a public GitHub repo, `WRITEUP.md` and a YouTube demo video under 3 minutes. Only what the video shows counts.

## What it is
Blanket Run helps a winter-relief volunteer group turn donated blankets and jackets into deliveries. It shows:
- what each **collection point** holds (as bundles),
- what each **night shelter** has asked for,
- which pickups each volunteer has **claimed**.

The core problem to solve is **keeping stock accurate** when:
- two volunteers claim the same bundle at once, or
- a shelter's needs change while a volunteer is on the way.

## Stack
- **Backend:** Go, on AWS Lambda (`provided.al2023`, arm64). It's one router binary behind an **API Gateway HTTP API**.
- **Data:** **DynamoDB**, a single table `BlanketRun` with GSI1 (on-demand billing).
- **Frontend:** Next.js App Router as a static export (`output: 'export'`), hosted on **AWS Amplify Hosting** (manual zip deploy).
- **IaC:** **AWS SAM** (`template.yaml`). Region `ap-south-1`.
- **Auth:** none, by design. The volunteer picks a name, which is stored in localStorage. Cognito is cut.

## Layout
```
template.yaml  samconfig.toml  Makefile
backend/cmd/api      Lambda entry + router
backend/cmd/seed     seed/reset data (works against AWS or DynamoDB Local)
backend/internal/store   DynamoDB access: State, Claim, Release, Deliver, Retarget, UpdateNeeds
backend/internal/api     HTTP handlers, JSON error mapping
web/                 Next.js app (app/, components/, lib/api.ts)
scripts/race.sh      fires two concurrent claims at the live API
```

## Commands
| Command | What it does |
|---|---|
| `make dev-db` | start DynamoDB Local in Docker on :8000 and create the table |
| `make test` | `go test ./...` against DynamoDB Local (integration tests incl. 50-goroutine race) |
| `make seed` / `make reset` | load or wipe and reload demo data (`TABLE`, `DDB_ENDPOINT` env vars) |
| `make deploy-api` | `sam build && sam deploy` |
| `make deploy-web` | `next build`, zip `web/out`, deploy to the Amplify app from the stack outputs |
| `make race` | `scripts/race.sh`: two concurrent claims on one bundle; expect one 200 and one 409 |
| `make run-api` | run the API on :8080 against DynamoDB Local |
| `make lint` | `go vet ./...`, `sam validate --lint`, `npm run lint` |
| `make dev-db` + `make run-api` + `npm --prefix web run dev` | full local stack (set `NEXT_PUBLIC_API_URL` in `web/.env.local`) |

## Data model (single table)
| Entity | PK | SK | GSI1PK / GSI1SK |
|---|---|---|---|
| Collection point | `POINT#<id>` | `META` | `POINT` / id |
| Bundle | `BUNDLE#<id>` | `META` | `BUNDLE` / `<pointId>#<id>` |
| Shelter | `SHELTER#<id>` | `META` | `SHELTER` / id |
| Idempotency record | `IDEM#<key>` | `IDEM` | n/a (`ttl` attribute, 24 h) |

Bundle fields: `items{blankets,jackets}`, `status` (AVAILABLE, CLAIMED or DELIVERED), `claimedBy`, `shelterId`, `claimedAt`, `version`, `needsVersionSeen`.
Shelter fields: `needs{blankets,jackets}`, `needsVersion`, `updatedAt`.

## API
| Method | Path | Notes |
|---|---|---|
| GET | `/state` | points, bundles, shelters |
| POST | `/bundles/{id}/claim` | `{volunteer, shelterId, expectedVersion}`; 409 `ALREADY_CLAIMED` |
| POST | `/bundles/{id}/release` | `{volunteer}`; 409 `NOT_CLAIM_OWNER` |
| POST | `/bundles/{id}/deliver` | `{volunteer, ackNeedsVersion}`; 409 `NEEDS_CHANGED` with current needs |
| POST | `/bundles/{id}/retarget` | `{volunteer, shelterId}` |
| PUT | `/shelters/{id}/needs` | `{needs, expectedVersion}`; 409 `STALE_VERSION` |

Errors are always `{"code": "...", "message": "...", "details": {...}}`.

## Conventions (follow these)
- **The bundle is the unit of stock.** Never add per-item counters at collection points; stock is derived from AVAILABLE bundles.
- **Every mutation is conditional.**
  - Use `TransactWriteItems` or a `ConditionExpression` on `version`, `status`, `claimedBy` or `needsVersion`. No read-modify-write without a condition.
  - Map `CancellationReasons` to typed errors (`store.ErrAlreadyClaimed`, `ErrNeedsChanged`, `ErrNotOwner`, `ErrStaleVersion`), then to HTTP 409 in `internal/api`.
- **Every POST accepts an `Idempotency-Key` header.** A replay returns the stored response.
- Go:
  - `internal/` packages, wrap errors with `%w`, pass `context.Context` first.
  - No globals except the SDK client built in `main`.
  - Table-driven tests; integration tests skip cleanly if DynamoDB Local isn't up.
- Frontend:
  - All calls go through typed `web/lib/api.ts`. No state library; poll `/state` every 3 s.
  - Errors must be plain language ("Asha already claimed this bundle").
- Keep it small: anything that isn't in the demo video doesn't earn points. Prefer cutting a feature to shipping it half-broken.
- Git: small real commits (history must match the event dates). **Never add Claude or any AI as co-author**, and no "Generated with" lines in commits or PRs.

## Deployed (ap-south-1, stack `blanket-run`)
- API: https://kvldjize9k.execute-api.ap-south-1.amazonaws.com
- Web: https://main.d3njc02i4sbjp5.amplifyapp.com (Amplify app `d3njc02i4sbjp5`)
- `make outputs` prints these from CloudFormation.
- Gotcha: in `template.yaml` flow maps, quote paths with `{id}`.
