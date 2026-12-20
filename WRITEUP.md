# Blanket Run: Writeup

**WINTER HACKS 2026 (WeMakeDevs x AWS Builder Center)** · solo entry by Yash Sejani

| | |
|---|---|
| 🌐 Live app | https://main.d3njc02i4sbjp5.amplifyapp.com |
| 🔌 Live API | https://kvldjize9k.execute-api.ap-south-1.amazonaws.com/state |
| 🎥 Demo video | https://youtu.be/nDrPyRhOZf8 |
| 💻 Code | https://github.com/YashSejani/blanket-run |

---

## TL;DR

Blanket Run is a small coordination tool for a winter-relief volunteer group. It turns donated blankets and jackets sitting at collection points into deliveries to the night shelters that need them.

The interesting part isn't the CRUD. It's that **stock stays correct when people act at the same time**:

- When two volunteers claim the same bundle in the same instant, **exactly one wins**. The other is told who has it.
- When a shelter's needs change while a volunteer is on the way, the delivery is **not silently applied against stale numbers**. The volunteer is told what changed and chooses what to do.

Both guarantees are enforced by the database (DynamoDB conditional writes and transactions), not by the UI. They hold for two browser tabs, two phones, or 50 goroutines hammering the same bundle.

---

## 1. The problem

Every December, cold waves in North India push night-shelter occupancy up sharply. Relief drives respond by collecting blankets and jackets at a few drop points (a gurudwara, a community hall, an RWA office) and having volunteers run them to shelters.

The coordination usually happens in a WhatsApp group, and it fails in predictable ways:

1. **Double pickups.** Two volunteers read "B3 at Karol Bagh is ready" and both drive there. One trip is wasted, in the cold, at night.
2. **Wrong deliveries.** A shelter calls in "we're fine on jackets now" while someone is already carrying jackets there. Those jackets were needed somewhere else.
3. **No one knows what's left.** Stock is reconstructed from scrolling chat history.

These aren't UI problems. They're **concurrency problems**: several people read the same state and act on it, and the state changes underneath them. That is the problem this project sets out to solve properly.

### Who it's for

- **Volunteers** with a phone and a two-wheeler, who need to know "what can I pick up, and where should it go?"
- **Shelter coordinators**, who need to update what their shelter still needs without phoning anyone.
- **The drive organiser**, who needs to see stock at each drop point at a glance.

---

## 2. What I built

A single-page web app with three columns, which map one-to-one to the workflow:

| 1. Drop points | 2. Shelters | 3. My deliveries |
|---|---|---|
| Every available bundle at each collection point, e.g. "10 blankets + 4 jackets". Pick a shelter (the best match is pre-selected) and **Claim**. | What each shelter still needs, an **Update needs** editor for the coordinator, and who is on the way. | Your claimed bundles: **Mark delivered**, or **Release** it back to the pool. |

Key behaviours:

- **Claim race:** the losing volunteer gets a plain-language message, *"Asha already claimed this bundle."*, not an error code.
- **Needs-changed banner:** if the target shelter's needs change after you claimed, your delivery card turns amber and offers three explicit choices:
  - **Take it to {another shelter} instead**: the app suggests the shelter that still needs the most of what you're carrying.
  - **Deliver here anyway:** you've seen the new numbers and still want to deliver.
  - **Release bundle:** put it back for someone else.
- **Built-in race demo:** a button fires two simultaneous claims (Asha and Ravi) at the live API, so anyone can see the guarantee working without two devices.
- **Live updates** by polling `/state` every 3 seconds, paused while the tab is hidden.
- **No sign-up friction:** pick your name from a list. It's stored in the browser.

### What I deliberately did *not* build

The judging guidance says *"one feature that runs beats five that almost do"*, and I took that literally. I cut:

| Cut | Why |
|---|---|
| Authentication (Cognito) | It's a day of work, and it adds a login screen to a 3-minute video without touching the core problem. The data model already records `claimedBy`, so adding identity later is additive. |
| Claim expiry | Needs a TTL plus a stream consumer. It's the first thing I'd add (see §7). |
| Maps and routing | They look nice but don't make stock any more correct. |
| Splitting bundles | Deliberate design choice; see §4.1. |

---

## 3. How AWS fits

```
Browser ──► Amplify Hosting (static Next.js export on a CDN)
   │
   └──fetch──► API Gateway HTTP API ──► Lambda (Go, arm64) ──► DynamoDB (BlanketRun)
                                              │
                                              └──► CloudWatch Logs
            (all of the above defined in one AWS SAM template.yaml)
```

Everything runs in **ap-south-1 (Mumbai)**, close to the users this is for.

| Service | Role | Why this and not something else |
|---|---|---|
| **Amazon DynamoDB** | The single source of truth: one table, `BlanketRun`, plus one GSI. | Its **conditional writes** and **`TransactWriteItems`** are exactly the primitive this problem needs: an atomic "check and set" across several items, with no locks to manage and no database server to run. On-demand billing costs effectively nothing at this scale. |
| **AWS Lambda** (Go, `provided.al2023`, arm64) | One router binary serves all six routes. | Go gives small binaries and fast cold starts; arm64 (Graviton) is cheaper per ms. One function instead of six keeps the deploy and IAM surface small. |
| **Amazon API Gateway** (HTTP API) | Public HTTPS endpoint, CORS, throttling (burst 50, rate 25 req/s). | HTTP API is cheaper and simpler than REST API, and we don't need REST API's extras. The throttle is a cheap guard for an unauthenticated demo. |
| **AWS Amplify Hosting** | Serves the static Next.js export over a CDN. | No server needed for a static site. The Amplify app itself is declared in the SAM template, and `make deploy-web` builds, zips and deploys it. |
| **AWS SAM / CloudFormation** | All of the above is one `template.yaml`, deployed as the stack `blanket-run`. | Reproducible: `make deploy-api && make seed && make deploy-web` recreates the whole system in a fresh account. `sam delete` removes it. |
| **Amazon CloudWatch Logs** | Structured JSON logs from Lambda, kept for 14 days. | Every rejected request is logged with its code (`ALREADY_CLAIMED`, `NEEDS_CHANGED`, …), so you can *see* the contention happen. The demo video shows this. |

**Cost:** for this workload all of it sits inside the AWS free tier, so effectively ₹0.

---

## 4. The consistency design (the core of the project)

### 4.1 The bundle is the unit of stock

The tempting model is a counter per collection point: `karol-bagh.blankets = 28`. Every claim then becomes "read the counter, subtract, write it back", which is a classic lost-update race, and counters drift.

Instead, stock is a set of **bundles** (e.g. B3 = 10 blankets + 4 jackets) that are never split. A bundle moves through one small state machine:

```
AVAILABLE ──claim──► CLAIMED ──deliver──► DELIVERED
    ▲                   │
    └─────release───────┘      (retarget: CLAIMED → CLAIMED, new shelter)
```

A collection point's stock is **derived**: the sum of its AVAILABLE bundles. There's no counter to drift, and every stock change is a single-item state transition, which a conditional write can guard.

That matches reality too: volunteers carry bags, not individual blankets.

### 4.2 Two volunteers, one bundle

A claim is one DynamoDB transaction:

```text
Update        BUNDLE#B3   SET status=CLAIMED, claimedBy=:v, shelterId=:s,
                              needsVersionSeen=:nv, version = version + 1
                          IF  status = AVAILABLE AND version = :expectedVersion
ConditionCheck SHELTER#s  IF  needsVersion = :nv     (the needs the volunteer saw)
Put           IDEM#<key>  IF  attribute_not_exists(PK)
```

DynamoDB serialises conflicting transactions on the same item. When Asha and Ravi race:

- One transaction commits.
- The other is cancelled with `ConditionalCheckFailed` on the bundle.

I ask for `ReturnValuesOnConditionCheckFailure = ALL_OLD`, so the loser's error already contains the current bundle, including `claimedBy`. The API maps that to:

```json
HTTP 409
{ "code": "ALREADY_CLAIMED",
  "message": "Asha already claimed this bundle.",
  "details": { "claimedBy": "Asha", "claimedAt": "…" } }
```

There's no second read and no window for a third request to change things between the failure and the message.

`TransactionConflict` (two transactions colliding mid-flight, as opposed to a failed condition) is retried up to 4 times with backoff. If it still conflicts, the API returns a clean `503 BUSY`.

### 4.3 A shelter's needs change mid-route

Each shelter carries a `needsVersion`, which goes up by one on every change: a coordinator's edit, or a delivery reducing the needs.

1. **On claim,** the bundle records `needsVersionSeen`, the version the volunteer based their decision on.
2. **On delivery,** the shelter update is conditional:
   ```text
   Update SHELTER#s  SET needs = needs − bundle.items, needsVersion = needsVersion + 1
                     IF  needsVersion = :ackNeedsVersion
   ```
3. **If the needs moved,** the transaction is cancelled and the API returns `409 NEEDS_CHANGED` with the **current** needs. The UI already shows the amber banner before you even press the button, because it compares `needsVersion` with `needsVersionSeen` on every poll.

The volunteer's three choices map to explicit API calls:

- **Deliver anyway:** `deliver` with `ackNeedsVersion` set to the version they've now seen.
- **Retarget:** `retarget`, conditional on the bundle still being theirs and on the new shelter's version.
- **Release:** `release`, conditional on `claimedBy = me`.

The design principle is that **the system never silently resolves a conflict on a human's behalf.** It detects the conflict atomically, then puts a clear decision in front of the person standing at the shelter door.

The same `needsVersion` doubles as an **optimistic lock for coordinators**. Two people editing the same shelter can't overwrite each other: the second edit gets `409 STALE_VERSION`.

### 4.4 Retries are safe (idempotency)

Volunteers will be on patchy mobile data. A request can succeed on the server while the response is lost, and the client retries.

Every POST carries an `Idempotency-Key` (a UUID made in the browser). An `IDEM#<key>` record, holding a fingerprint of the request and the JSON response, is written **inside the same transaction** as the mutation. So:

- **A replay with the same key** returns the stored response, with no second claim and no double delivery.
- **The same key with a different body** returns `422 IDEMPOTENCY_KEY_REUSED`.
- **Old keys expire** after 24 hours via DynamoDB TTL.

Because the idempotency record and the state change commit atomically, there is no "applied but not recorded" gap.

### 4.5 Rules I held myself to

- **Every mutation is conditional.** There is no read-modify-write anywhere without a condition on `status`, `version`, `claimedBy` or `needsVersion`.
- **Errors are typed end to end.** DynamoDB cancellation reasons map to domain errors (`ErrAlreadyClaimed`, `ErrNeedsChanged`, `ErrNotOwner`, `ErrStaleVersion`), then to HTTP 409s. Every error has the same shape: `{code, message, details}`.
- **Messages are written for volunteers, not developers.**

---

## 5. Execution: how I know it works

I didn't want to *claim* correctness; I wanted to demonstrate it.

| Check | Result |
|---|---|
| **50 goroutines** claim the same bundle at once (integration test against DynamoDB Local) | Exactly **1 winner, 49 `ALREADY_CLAIMED`** |
| **Live race** against the deployed API (`make race`: two concurrent curls) | **`200` + `409 ALREADY_CLAIMED`** |
| In-app **Race demo** button against the live API | ✅ one volunteer, ❌ the other, with the winner's name |
| Needs edited after a claim, then deliver with the stale version | `409 NEEDS_CHANGED` with fresh needs; retarget then deliver succeeds |
| Two coordinators edit the same shelter concurrently | One succeeds; the other gets `409 STALE_VERSION`, with no lost update |
| Idempotent replay of a claim | Same response returned; the bundle's `version` advances only once |
| Only the claimer can release | Others get `409 NOT_CLAIM_OWNER` |

The store has **10 table-driven integration tests**. They run against real DynamoDB semantics through DynamoDB Local in Docker (`make test`), not mocks, because the behaviour under test *is* DynamoDB's conditional logic. The tests skip cleanly if DynamoDB Local isn't running.

`make lint` runs `go vet`, `sam validate --lint` and ESLint.

### Engineering choices worth calling out

- **One `http.ServeMux` serves both locally and on Lambda.** A thin adapter converts API Gateway v2 events into `http.Request`, so the same handlers run under `make run-api` and in Lambda. There's no separate "Lambda code path" to drift.
- **Single-table design.** Entity keys are `POINT#`, `BUNDLE#`, `SHELTER#` and `IDEM#`. One GSI (`GSI1`) lists each entity type, so `/state` is three `Query` calls and never a `Scan`.
- **Small surface.** There are six routes, one Lambda and one table, and the backend uses only the AWS SDK and the Lambda runtime library.
- **Infrastructure as code** for everything, including the Amplify app.

---

## 6. Design and usability

- **The layout *is* the workflow.** The columns are labelled 1 → 2 → 3, and a "How it works" strip explains it on first visit.
- **Smart defaults:** the shelter picker pre-selects the best match for each bundle and shows *"X of Y items are still needed there"*.
- **Plain language everywhere.** Users see *"Ravi already claimed this bundle"*, never `ConditionalCheckFailedException`.
- **Conflicts are decisions, not dead ends.** The needs-changed banner always offers a way forward.
- **Mobile-friendly:** volunteers use phones, so the layout collapses to one column with large tap targets.
- **Empty and loading states** are handled, e.g. "All covered" when a shelter needs nothing.

---

## 7. Known limitations and what I'd do next

Being honest about the edges:

| Limitation | Next step |
|---|---|
| **No authentication.** Anyone can pick any name, so `claimedBy` is a correctness guard, not a security boundary. | Cognito user pools with *volunteer* and *coordinator* groups. Use the JWT `sub` as `claimedBy`, and an API Gateway JWT authorizer to restrict needs edits to coordinators. |
| **Abandoned claims hold stock forever.** | A claim lease (`claimExpiresAt`), plus an EventBridge Scheduler job, or a DynamoDB TTL item with a Stream consumer, that conditionally releases expired claims. |
| **Polling every 3 s.** It's fine for a handful of volunteers, but wasteful at scale. | API Gateway WebSockets, or AppSync subscriptions driven by DynamoDB Streams. |
| **Single drive.** There is no multi-tenant separation. | Prefix keys with `DRIVE#<id>` and scope the GSI per drive. |
| **Volunteers need the app open.** | SMS or WhatsApp alerts (SNS / Pinpoint) when a claimed delivery's shelter changes its needs. |

---

## 8. AI tools used

As the rules require, I'm disclosing the AI assistance I used.

**Tool:** Claude Code (Anthropic), used as a pair-programmer in the terminal throughout the build.

**What it helped with:**
- **Planning:** turning the brief into an MVP scope, the data model and a time-boxed schedule. That included the explicit cut list above.
- **Scaffolding:** the SAM template, the Makefiles, the deploy script and the initial Go and Next.js structure.
- **Implementation pairing:** the DynamoDB transaction code, the cancellation-reason mapping, the Lambda adapter and the React components were written with AI assistance, then reviewed, run and tested.
- **Debugging:** e.g. a SAM template parse error caused by `{id}` in YAML flow maps, and React lint rules about state updates in effects.
- **Documentation:** first drafts of the README and of this writeup, which I edited.

**What I owned:**
- the problem framing and persona;
- the consistency design decisions (bundles as the unit of stock, versioned needs, never silently resolving a conflict);
- what to cut;
- verifying behaviour against real AWS.

Every claim in §5 comes from a test or a live request I ran, not from generated text.

---

## 9. Third-party code

- [aws-sdk-go-v2](https://github.com/aws/aws-sdk-go-v2) and [aws-lambda-go](https://github.com/aws/aws-lambda-go): Apache-2.0
- [Next.js](https://github.com/vercel/next.js), React and Tailwind CSS: MIT
- [DynamoDB Local](https://hub.docker.com/r/amazon/dynamodb-local), used for tests only

All the application code in this repository was written during the hackathon (December 2026), as the commit history shows.
