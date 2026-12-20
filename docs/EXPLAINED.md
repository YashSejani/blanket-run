# Blanket Run, explained from zero

A plain-language walkthrough of everything we built, written for someone new to AWS.
Read it top to bottom once. After that, use the headings to jump around.

---

## Part 1: What problem are we solving?

Picture a winter-relief group in Delhi during a cold wave:

- People drop off **donated blankets and jackets** at a few **drop points** (a gurudwara, a community hall, an RWA office).
- **Night shelters** across the city need those items.
- **Volunteers** pick items up from drop points and carry them to shelters.

Today they coordinate on WhatsApp, which causes three problems:

1. **Two volunteers go for the same pile.** One of them wastes a trip.
2. **A shelter's needs change while someone is on the way.** For example, they got jackets from somebody else, so 10 more jackets aren't useful there now.
3. **Nobody knows what's actually left** at each drop point.

**Blanket Run** is a small website that fixes this. Everyone sees the same live board, and the system **guarantees** that the same bundle can never be claimed twice.

---

## Part 2: The app in one picture

```mermaid
flowchart LR
    U["📱 Volunteer's browser"] -->|"1. loads the website"| A["AWS Amplify<br/>(hosts the website files)"]
    U -->|"2. asks for data / sends actions"| G["API Gateway<br/>(the front door for the API)"]
    G -->|"3. runs our code"| L["AWS Lambda<br/>(our Go program)"]
    L -->|"4. reads / writes"| D[("DynamoDB<br/>(the database)")]
    L -.->|"writes logs"| C["CloudWatch<br/>(log book)"]
```

A restaurant analogy:

| Restaurant | Blanket Run | AWS service |
|---|---|---|
| The menu card you hold | The website you see | **Amplify** hosts it |
| The waiter who takes your order | Receives requests from the browser | **API Gateway** |
| The chef who cooks | Our Go code that does the work | **Lambda** |
| The pantry / storeroom | Where all data is kept | **DynamoDB** |
| The kitchen's diary | Record of everything that happened | **CloudWatch Logs** |
| The blueprint of the restaurant | One file that describes all of the above | **AWS SAM** (`template.yaml`) |

---

## Part 3: The words you need (AWS basics)

**AWS (Amazon Web Services):** you rent computers, databases and other building blocks from Amazon over the internet instead of buying your own servers. You pay only for what you use, and a new account has a **Free Tier**.

**Region:** AWS has data centres all over the world, and each group is a region. We use **`ap-south-1` = Mumbai**.
> ⚠️ This is why you couldn't see anything at first. The AWS console shows **one region at a time**. If the region picker at the top right says "N. Virginia", you'll see nothing. Switch it to **Asia Pacific (Mumbai)**.

**Account:** your AWS account, which has an ID number ending in 9809. Everything we create lives inside it.

**IAM (Identity and Access Management):** decides *who is allowed to do what*.
- Your laptop talks to AWS as the IAM user **`yash-admin`**.
- Our Lambda function also gets its own small set of permissions (a **role**). It's allowed to read and write **only our table**, nothing else. This is the "least privilege" idea.

**Console:** the AWS website where you click around (https://console.aws.amazon.com).

**CLI:** the `aws` command in your terminal. It does the same things as the console, but by typing.

**Serverless:** you never manage a server. You don't install Linux, patch it, or keep it running. You hand AWS your code or data, and AWS runs it when needed. You pay per use, and if nobody uses the app it costs about ₹0.

---

## Part 4: Each AWS service we use, in detail

### 4.1 DynamoDB: the database
**What it is:** a NoSQL database, run entirely by AWS. Think of it as a giant, very fast lookup table: give it a **key** and it gives you back the **item**.

**How it's different from PostgreSQL (which you know):**
| PostgreSQL | DynamoDB |
|---|---|
| Many tables, JOINs, any SQL query | Usually **one table**, no JOINs, you design keys around the questions you'll ask |
| You run or pay for a server | No server; pay per read and write |
| `SELECT ... WHERE anything` | Fast only when you look up by **key** (or an index) |

**Our table is called `BlanketRun`.** Every row ("item") has two key parts:
- **PK** (partition key): roughly "which thing is this"
- **SK** (sort key): a second part of the key

| What | PK | SK | Example data |
|---|---|---|---|
| Drop point | `POINT#karol-bagh` | `META` | name, area |
| Bundle | `BUNDLE#B3` | `META` | 10 blankets + 4 jackets, status, who claimed it, version |
| Shelter | `SHELTER#sarai-kale-khan` | `META` | needs (40 blankets, 12 jackets), needsVersion |
| Idempotency record | `IDEM#<random key>` | `IDEM` | saved response (explained in Part 6) |

**GSI1 (Global Secondary Index):** a second way to look items up. It's like a second copy of the table sorted by a different key. We use it to answer "give me **all** bundles" or "all shelters" with a single query (`GSI1PK = BUNDLE`).

**Billing mode:** on-demand, meaning you pay per request with no fixed cost. Our demo usage fits easily in the free tier.

**The superpower we rely on: conditional writes and transactions.** Part 6 explains this, and it's the heart of the project.

### 4.2 Lambda: our code, run on demand
**What it is:** you upload a program, and AWS runs it **only when a request arrives**. It wakes up, does the job, and goes back to sleep.

**Ours:**
- It's written in **Go** and compiled into one file called `bootstrap`.
- It runs on **`provided.al2023`**, AWS's "bring your own binary" Linux environment. That's how Go runs on Lambda.
- It runs on **`arm64`** (Graviton processors), which is cheaper and fast.
- Memory: 256 MB, with a 10-second timeout.
- **One function handles all routes** (claim, deliver, and so on). That's simpler than six separate functions.

**Cold start:** the first request after a quiet period takes a little longer (a few hundred ms) because AWS has to start your program. Go starts very fast, so this is small.

### 4.3 API Gateway (HTTP API): the front door
**What it is:** gives our Lambda a public web address (URL) and forwards HTTP requests to it.

Our URL: `https://kvldjize9k.execute-api.ap-south-1.amazonaws.com`

It also does two important jobs for us:
- **CORS:** browsers block a website from calling a *different* website's API unless that API says "I allow it". Our website lives on `amplifyapp.com` and the API on `execute-api...amazonaws.com`, so API Gateway is configured to say "yes, allowed".
- **Throttling:** at most about 25 requests per second (bursts of 50). This protects us from someone spamming the API and running up a bill.

The routes it knows:

| Method | Path | Meaning |
|---|---|---|
| GET | `/state` | "Show me everything" (points, bundles, shelters) |
| POST | `/bundles/{id}/claim` | "I'll take this bundle to this shelter" |
| POST | `/bundles/{id}/release` | "I can't do it, put it back" |
| POST | `/bundles/{id}/deliver` | "I delivered it" |
| POST | `/bundles/{id}/retarget` | "Take it to a different shelter instead" |
| PUT | `/shelters/{id}/needs` | Shelter coordinator: "this is what we need now" |

### 4.4 Amplify Hosting: hosts the website
**What it is:** puts your website files on Amazon's global network (a CDN) so they load fast anywhere.

Our website is **Next.js**, built as a **static export**. That means `npm run build` turns it into plain HTML, CSS and JS files in `web/out/`, with no server needed. We zip that folder and upload it to Amplify.

Live site: **https://main.d3njc02i4sbjp5.amplifyapp.com**

### 4.5 CloudWatch Logs: the diary
Everything our Lambda prints goes to **CloudWatch Logs** automatically. We print structured JSON lines like:
```json
{"level":"WARN","msg":"request rejected","code":"ALREADY_CLAIMED","details":{"claimedBy":"Asha"}}
```
So in the console you can *see* the system rejecting the second volunteer. That makes good footage for the demo video. Logs are kept for 14 days.

### 4.6 CloudFormation and AWS SAM: the blueprint
**The problem:** clicking around the console to create a table, a function, permissions, an API and so on is slow, error-prone and impossible to repeat exactly.

**The solution, Infrastructure as Code:** write down *what you want* in a file, and let AWS create it.

- **CloudFormation** is AWS's engine that reads such a file and creates everything. The group of things it creates is called a **stack**. Ours is named **`blanket-run`**.
- **AWS SAM** (Serverless Application Model) is a shorter, friendlier way to write that file for serverless apps. It's converted into CloudFormation behind the scenes.

Our file is **`template.yaml`**, and it describes:
1. the DynamoDB table and its index,
2. the HTTP API with CORS and throttling,
3. the Lambda function, its permissions, and which routes call it,
4. a log group (14-day retention),
5. the Amplify app and its `main` branch.

`samconfig.toml` stores the settings (stack name, region), so deploying is a single command.

**Why this matters:** anyone, including a judge, can recreate the whole backend in their own AWS account with `make deploy-api`. And deleting the stack removes everything cleanly.

---

## Part 5: What happens when you click a button (end to end)

### Opening the website
1. Your browser downloads the HTML/JS from **Amplify**.
2. The page's JavaScript calls `GET /state` on **API Gateway**.
3. API Gateway wakes up our **Lambda**.
4. Lambda runs three queries on **DynamoDB** (via GSI1): all points, all bundles, all shelters.
5. Lambda returns JSON, and the page draws the three columns.
6. **Every 3 seconds** the page asks again (this is called *polling*). That's how you see other volunteers' actions almost live, without anything complicated like WebSockets.

### Clicking "Claim" on Bundle B3
1. The browser sends `POST /bundles/B3/claim` with `{volunteer: "Ravi", shelterId: "sarai-kale-khan", expectedVersion: 1}` and a random **Idempotency-Key** header.
2. API Gateway passes it to Lambda.
3. Lambda (`backend/internal/api/api.go`) checks the input (is the name present? is the shelter present?).
4. It calls `store.Claim` (`backend/internal/store/ops.go`), which:
   - reads the bundle and the shelter,
   - sends **one DynamoDB transaction** (details in Part 6).
5. DynamoDB either **accepts** it (200 OK, "You claimed bundle B3") or **rejects** it (409, "Asha already claimed this bundle").
6. Lambda writes a log line to CloudWatch.
7. The page shows a green or orange message and refreshes the board.

---

## Part 6: The clever part, keeping stock correct

This is what the judges care about most, and it's your best interview story.

### Idea 1: the bundle is the unit of stock
We never keep a counter like "Karol Bagh has 28 blankets". Instead, donations are grouped into **bundles** (for example "B3 = 10 blankets + 4 jackets"), and a bundle is **never split**.

So "what's at Karol Bagh?" is just "which bundles at Karol Bagh are AVAILABLE?". There's **no counter that can go wrong**.

Each bundle moves through simple states:
```mermaid
stateDiagram-v2
    [*] --> AVAILABLE
    AVAILABLE --> CLAIMED: claim
    CLAIMED --> AVAILABLE: release
    CLAIMED --> CLAIMED: retarget to another shelter
    CLAIMED --> DELIVERED: deliver
    DELIVERED --> [*]
```

### Idea 2: two people claim at the same instant (the race)
**What would go wrong without protection:**
```
Asha reads B3 → AVAILABLE ✅
Ravi reads B3 → AVAILABLE ✅
Asha writes "claimed by Asha"
Ravi writes "claimed by Ravi"   ← silently overwrites Asha 😱
```
Both think they have it, and both drive there.

**What we do instead: a conditional write.** We tell DynamoDB:
> "Set status = CLAIMED, claimedBy = Ravi, version = 2 **ONLY IF** status is still AVAILABLE **AND** version is still 1."

DynamoDB checks the condition and does the write **as one indivisible step** (atomically). Even if a thousand requests arrive at the same millisecond, it handles them one at a time:
```
Asha:  IF status=AVAILABLE AND version=1 → true  → write ✅ (version becomes 2)
Ravi:  IF status=AVAILABLE AND version=1 → false → REJECTED ❌
```
When a condition fails, DynamoDB can also send back the item as it currently is, so we can tell Ravi exactly **who** beat him: *"Asha already claimed this bundle."*

This technique is called **optimistic locking**. We don't lock anything in advance; we just check "is it still how I last saw it?" at write time. The `version` number is the "how I last saw it".

**Proof:** a test (`TestConcurrentClaimsExactlyOneWins`) starts **50 goroutines that all claim the same bundle at once**. Every run gives exactly **1 winner and 49 rejections**.

### Idea 3: transactions, all or nothing
A claim actually checks and writes **several items together** with DynamoDB **`TransactWriteItems`**:
1. **Update the bundle**, only if it's AVAILABLE and on the expected version.
2. **Check the shelter**: it must still have the needs version we just read.
3. **Save an idempotency record** (Idea 5).

Either **all three succeed, or none happen**. There's no half-done state. If DynamoDB cancels the transaction, it tells us *which* part failed (the "cancellation reasons"), and our code turns that into a clear message.

### Idea 4: a shelter's needs change mid-route
Each shelter has a **`needsVersion`** number that goes up every time its needs change.
- When Ravi claims a bundle, we remember the shelter's version at that moment (`needsVersionSeen = 1`).
- The coordinator then changes the needs, so the version becomes **2**.
- Ravi's card notices `2 ≠ 1` and shows a yellow banner: **"⚠️ This shelter changed its needs while you were on the way"**, with three choices:
  - **Take it to another shelter instead.** The app suggests the shelter that needs this bundle most.
  - **Deliver here anyway.**
  - **Release the bundle.**
- Even if Ravi's screen were out of date, the **server** refuses a delivery against the old version (`NEEDS_CHANGED`). So it's safe in the backend, not just in the UI.

On delivery, the shelter's needs go down automatically (never below 0). For example, it needed 40 blankets, got 10, and now needs 30.

The same version trick stops **two coordinators** from overwriting each other's edits (`STALE_VERSION`).

### Idea 5: idempotency, safe retries
Mobile networks drop. Suppose Ravi taps "Deliver", the request succeeds, but the response gets lost, so his phone retries. Without protection, would it deliver twice?

Every action carries a random **Idempotency-Key**. The first time, we save the result under that key, inside the same transaction. If the same key comes again, we **return the saved result** instead of doing the action again. It's the same idea you used in your Go wallet/ledger API to avoid charging twice.

### The error codes you'll see
| Code | HTTP | Plain meaning |
|---|---|---|
| `ALREADY_CLAIMED` | 409 | Someone else got this bundle first |
| `NEEDS_CHANGED` | 409 | The shelter's needs changed; decide again |
| `STALE_VERSION` | 409 | Your screen was out of date; refresh |
| `NOT_CLAIM_OWNER` | 409 | Only the person who claimed it can do this |
| `BUSY` | 503 | Lots of simultaneous edits; try again |
| `NOT_FOUND` | 404 | No such bundle or shelter |

---

## Part 7: The code, file by file

```
blanket-run/
├── template.yaml          ← the AWS blueprint (SAM)
├── samconfig.toml         ← deploy settings: stack name, region
├── Makefile               ← shortcuts: make test, make deploy-api, ...
├── CLAUDE.md / README.md  ← project notes and the public README
├── backend/               ← Go code (the Lambda)
│   ├── cmd/api/main.go        ← program start: runs on Lambda, or locally on :8080
│   ├── cmd/seed/main.go       ← loads the demo data (3 points, 8 bundles, 3 shelters)
│   ├── internal/api/api.go    ← HTTP routes, input checks, error → JSON
│   ├── internal/api/lambda.go ← converts API Gateway events ↔ normal HTTP
│   └── internal/store/        ← everything that talks to DynamoDB
│       ├── model.go     ← Bundle, Shelter, Point types
│       ├── store.go     ← keys, reads, transaction + retry + idempotency helper
│       ├── ops.go       ← Claim, Release, Deliver, Retarget, UpdateNeeds
│       ├── errors.go    ← friendly error messages
│       ├── admin.go     ← create table (local), seed, reset
│       └── store_test.go← 10 tests incl. the 50-goroutine race
├── web/                   ← Next.js website
│   ├── app/page.tsx           ← the main page: three columns, toasts
│   ├── lib/api.ts             ← typed functions that call the API
│   ├── lib/useBoard.ts        ← polling every 3 s, remembers your name
│   └── components/            ← BundleCard, ShelterCard, ClaimCard, RaceDemo
└── scripts/
    ├── race.sh            ← two simultaneous claims via curl
    └── deploy-web.sh      ← build website, zip, upload to Amplify
```

**One neat design choice:** the Go code is a normal `net/http` server. On your laptop it listens on port 8080; on Lambda, `lambda.go` translates AWS's request format into a normal HTTP request. **The same code runs in both places**, so you can test everything locally.

---

## Part 8: Testing locally, without AWS

**DynamoDB Local** is a free copy of DynamoDB that runs on your laptop in Docker. The tests use it, so they're fast and cost nothing.

1. Start the local database (Docker Desktop must be running):
   ```bash
   make dev-db
   ```
2. Run all the tests:
   ```bash
   make test
   ```
3. Optionally, run the API locally on :8080:
   ```bash
   make run-api
   ```

---

## Part 9: How deploying works

**Backend** (`make deploy-api`):
1. `sam build` compiles the Go code for Linux/ARM into `bootstrap` (using `backend/Makefile`).
2. `sam deploy` uploads it to an S3 bucket that SAM manages, then tells **CloudFormation** to create or update the stack from `template.yaml`.
3. CloudFormation creates the table, function, API, permissions, logs and Amplify app, then prints the **outputs** (API URL, website URL).

**Demo data** (`make reset`): wipes the table and loads 3 drop points, 8 bundles and 3 shelters.

**Website** (`make deploy-web`, i.e. `scripts/deploy-web.sh`):
1. Reads the API URL from the stack outputs.
2. Runs `npm run build` with that URL baked in, which produces `web/out/`.
3. Zips it, asks Amplify for an upload link, uploads, starts the deployment, and waits until it's live.

---

## Part 10: Seeing it all in the AWS console

**First set the region (top right) to Asia Pacific (Mumbai).** Then:

| What to look at | Where | What you'll see |
|---|---|---|
| Everything we created | **CloudFormation → Stacks → blanket-run → Resources** | The full list, created from `template.yaml` |
| The data | **DynamoDB → Tables → BlanketRun → Explore table items** | Bundles flip to `CLAIMED`, `claimedBy`, `version` changes |
| The code | **Lambda → Functions → blanket-run-ApiFunction-…** | Settings, permissions, monitoring graphs |
| The logs | **Lambda → Monitor → View CloudWatch logs** (or CloudWatch → Log groups) | `"request rejected" ... ALREADY_CLAIMED` lines |
| The API | **API Gateway → APIs** | The routes listed in Part 4.3 |
| The website | **Amplify → blanket-run** | The live URL and deployment history |

> The table overview's "item count" shows 0 for a while. That's normal: AWS only updates that number about every 6 hours. Use **Explore table items** to see the real data.

---

## Part 11: Cost

For a hackathon demo, roughly **₹0**:
- **Lambda:** 1 million requests per month free.
- **DynamoDB on-demand:** tiny usage, and 25 GB of storage is free.
- **API Gateway HTTP API:** about $1 per million requests, and we're nowhere near that.
- **Amplify Hosting:** within the free tier for this traffic.
- **CloudWatch Logs:** tiny, and kept only 14 days.

A good habit: in the console, go to **Billing → Budgets** and create a **$5 budget alert**, so you get an email if anything ever costs money.
To delete everything after the event, run this (it also deletes the data):
```bash
sam delete --stack-name blanket-run --region ap-south-1
```

---

## Part 12: What we deliberately left out (and why)

| Not built | Why it's fine for now | How we'd add it |
|---|---|---|
| Login | Volunteers just pick a name; the demo needs no accounts | **Amazon Cognito**, with volunteer and coordinator roles |
| Abandoned claims | Someone might claim and never go | DynamoDB **TTL** + **Streams** to auto-release after X hours |
| Maps and routes | Not needed to prove the core idea | Amazon Location Service |
| Real-time push | Polling every 3 s is good enough | API Gateway WebSockets or AppSync |
| SMS alerts | Nice to have | Amazon SNS |

Judges value **one feature that fully works** over five half-done ones, so these make good "what I'd do next" points.

---

## Part 13: How to explain it in 30 seconds (interview or video)

> "Blanket Run helps winter-relief volunteers get donated blankets to the night shelters that need them. The hard part is correctness: two volunteers can tap 'claim' on the same bundle at the same moment, and a shelter's needs can change while someone is on the way. I modelled the bundle as the unit of stock, so there are no counters to drift. Every claim is a single DynamoDB transaction with a condition on the bundle's status and version, so exactly one claim can win; a test with 50 concurrent goroutines proves it. Shelter needs carry a version number, so a stale delivery is rejected and the volunteer is asked to reroute. Every action has an idempotency key, so network retries are safe. It's a Go Lambda behind API Gateway, with DynamoDB and a Next.js site on Amplify, all defined in one SAM template."

---

## Part 14: Glossary

| Word | Meaning |
|---|---|
| **Atomic** | Happens completely or not at all, never half |
| **Conditional write** | "Write this only if the item still looks like X" |
| **Optimistic locking** | Don't lock in advance; check a version number at write time |
| **Transaction** | Several writes that all succeed or all fail together |
| **Idempotent** | Doing it twice has the same effect as doing it once |
| **Partition key / sort key** | The two parts of a DynamoDB item's address |
| **GSI** | A second index to look items up by a different key |
| **Cold start** | Extra delay when Lambda starts your code after being idle |
| **CORS** | Browser rule about which websites may call which APIs |
| **Stack** | All the resources CloudFormation created from one template |
| **Static export** | A website built into plain files, with no server needed |
| **Polling** | Asking the server for updates on a timer (every 3 s for us) |
| **Region** | A geographic AWS location; ours is Mumbai (`ap-south-1`) |
