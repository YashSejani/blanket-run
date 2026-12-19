# ❄️ Blanket Run

**Turn a pile of donated blankets into the right deliveries, without two volunteers driving to the same pickup.**

Built for **WINTER HACKS** (WeMakeDevs x AWS Builder Center), December 2026.

> 🎥 Demo video: _YouTube link: coming soon_  ·  🌐 Live app: https://main.d3njc02i4sbjp5.amplifyapp.com (frontend deploying Dec 20)  ·  📝 [Writeup](WRITEUP.md)

## The problem
During a North-India cold wave, relief groups collect blankets and jackets at a handful of drop points and run them to night shelters. Coordination happens over WhatsApp, which causes three problems:
- Two volunteers turn up for the same bundle.
- A shelter that already got jackets gets more.
- Nobody knows what's actually left at each drop point.

## What Blanket Run does
1. **See stock:** every collection point lists its bundles (e.g. "10 blankets + 4 jackets").
2. **See needs:** every shelter shows what it still needs, and the coordinator can update it at any time.
3. **Claim → deliver:** a volunteer claims a bundle for a shelter, picks it up and marks it delivered. Delivery reduces the shelter's open needs.

And it **stays correct under contention**:
- **Two volunteers claim the same bundle at the same moment.** Exactly one wins; the other immediately sees "Asha already claimed this bundle".
- **A shelter's needs change mid-route.** The volunteer's claim shows a *Needs changed* banner, and they can deliver anyway, re-target to a shelter that still needs it, or release the bundle.

## Architecture

```mermaid
flowchart LR
    V["Volunteers & shelter coordinators<br/>(browser)"] --> A["AWS Amplify Hosting<br/>Next.js static site"]
    V -- "fetch /state, /bundles/*, /shelters/*" --> G["Amazon API Gateway<br/>HTTP API"]
    G --> L["AWS Lambda<br/>Go (arm64, provided.al2023)"]
    L -- "TransactWriteItems +<br/>ConditionExpressions" --> D[("Amazon DynamoDB<br/>BlanketRun table + GSI1")]
    L --> C["Amazon CloudWatch Logs"]
    S["AWS SAM template.yaml"] -. "deploys" .-> G & L & D & A
```

| AWS service | Why |
|---|---|
| **DynamoDB** | Conditional writes and transactions give atomic claims with no locks or servers to run. On-demand billing stays within the free tier. |
| **Lambda (Go)** | A single router binary with fast cold starts on arm64. |
| **API Gateway HTTP API** | Cheaper and simpler than the REST API; handles CORS and throttling. |
| **Amplify Hosting** | Hosts the static Next.js export on a CDN; deployed with one `make` command. |
| **AWS SAM** | The whole backend plus the Amplify app is one reproducible `template.yaml`. |
| **CloudWatch** | Structured logs show every rejected claim (`ALREADY_CLAIMED`, `NEEDS_CHANGED`). |

## How stock stays accurate

**The bundle is the unit of stock.** Bundles are never split, so a collection point's stock is *derived* from its AVAILABLE bundles. There are no counters that can drift.

**Double-claim:** a claim is one DynamoDB `TransactWriteItems`:
```text
Update  bundle   SET status=CLAIMED, claimedBy=:v, version=version+1
                 IF  status = AVAILABLE AND version = :expected
Check   shelter  IF  attribute_exists(PK)
Put     IDEM#key IF  attribute_not_exists(PK)      -- idempotent retries
```
If two requests race, DynamoDB serialises them. The loser's transaction is cancelled with `ConditionalCheckFailed` on the bundle, and the API returns **409 `ALREADY_CLAIMED`** along with who holds it. A client retry with the same `Idempotency-Key` gets the original response back instead of a double claim.

**Needs changing mid-route:** shelters carry a `needsVersion` that is incremented on each edit (an optimistic lock, so two coordinators can't overwrite each other). A claim records the version it saw. Delivery is conditioned on `needsVersion = ackNeedsVersion`. If the shelter changed in between, the API returns **409 `NEEDS_CHANGED`** with the fresh needs, and the volunteer decides what to do: re-acknowledge, re-target or release.

## Data model (single table)
| Entity | PK | SK | GSI1PK / GSI1SK |
|---|---|---|---|
| Collection point | `POINT#<id>` | `META` | `POINT` / id |
| Bundle | `BUNDLE#<id>` | `META` | `BUNDLE` / `<pointId>#<id>` |
| Shelter | `SHELTER#<id>` | `META` | `SHELTER` / id |
| Idempotency record | `IDEM#<key>` | `IDEM` | n/a (TTL 24 h) |

## API
| Method | Path | Body | Conflict |
|---|---|---|---|
| GET | `/state` | n/a | n/a |
| POST | `/bundles/{id}/claim` | `{volunteer, shelterId, expectedVersion}` | `ALREADY_CLAIMED` |
| POST | `/bundles/{id}/release` | `{volunteer}` | `NOT_CLAIM_OWNER` |
| POST | `/bundles/{id}/deliver` | `{volunteer, ackNeedsVersion}` | `NEEDS_CHANGED` |
| POST | `/bundles/{id}/retarget` | `{volunteer, shelterId}` | `NOT_CLAIM_OWNER` |
| PUT | `/shelters/{id}/needs` | `{needs, expectedVersion}` | `STALE_VERSION` |

## Run it

**Prerequisites:** Go 1.22+, Node 20+, Docker, AWS CLI v2, AWS SAM CLI, and an AWS account (the free tier is enough).

**Locally:**
```bash
make dev-db
```
```bash
make test
```

**Deploy to AWS (ap-south-1):**
```bash
make deploy-api
```
```bash
make seed
```
```bash
make deploy-web
```

## Demo steps
1. `make reset` loads 3 Delhi drop points, 8 bundles and 3 night shelters.
2. Open the live app in two windows. Pick **Asha** in one and **Ravi** in the other.
3. Both click **Claim** on *Bundle B3 (Karol Bagh)* at the same time. Asha gets it; Ravi sees **"Asha already claimed this bundle"**.
4. Click **Race demo**: two claims fire in parallel from one page, with one ✅ and one ❌.
5. Run `make race`: the same race over curl against the live API, giving `200` and `409`.
6. In the DynamoDB console, the bundle item shows `status = CLAIMED, claimedBy = Asha, version = 2`.
7. As the **shelter coordinator**, lower *Sarai Kale Khan shelter*'s jacket need to 0. Ravi's in-flight claim shows **Needs changed**, and he re-targets it to *Yamuna Pushta shelter*.
8. `make test` shows 50 goroutines claiming one bundle with exactly 1 success.

## What I'd do next
- Cognito sign-in with volunteer and coordinator roles.
- Claim expiry using DynamoDB TTL, plus a Stream to release abandoned claims.
- A map view and route suggestions.
- SMS or WhatsApp alerts when a shelter's needs change.

## Credits
- [aws-sdk-go-v2](https://github.com/aws/aws-sdk-go-v2) and [aws-lambda-go](https://github.com/aws/aws-lambda-go) (Apache-2.0)
- [Next.js](https://github.com/vercel/next.js) (MIT)
- AI tools used: Claude Code (planning, scaffolding and code review assistance); details in [WRITEUP.md](WRITEUP.md).

## License
MIT
