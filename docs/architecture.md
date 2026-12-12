# Architecture and durability

## Processing path

```mermaid
flowchart LR
  A[CloudGuard synthetic event] --> B[EventBridge projection] --> Q[SQS]
  Q --> C[Consumer Lambda]
  Q -->|receive limit| D[Delivery DLQ]
  L[Local submit] --> M[Bounded channel] --> N[Local worker]
  M -.->|exhausted| T[Local dead letters]
  N --> G[Go parser and policy engine]
  C --> G
  G --> I[Scoped synthetic inventory]
  I --> X[Conditional transaction]
  X --> R[(Receipts)]
  X --> S[(Findings, resources, audit)]
  U[React console] --> H[Loopback REST API]
  P[Signed private API] --> V[API Lambda]
  H --> W[Go decision engine]
  V --> W
  W --> S
  S -->|audit inserts| F[Stream dispatcher]
  F --> K[Private S3 audit prefix]
  F -->|review opened| Y[Standard Step Functions]
  Y --> J[Worker Lambda]
  J --> E[Go workflow step]
  O[Local ticker] --> E
  E --> S
```

The two deployment modes use the same Go packages. `internal/core` defines the inventory, executor, journal and storage contracts. `internal/events` normalizes input and handles queue outcomes. `internal/store` implements optimistic concurrency with DynamoDB transactions or a process-local mutex. `internal/api` maps authenticated identities to tenant-scoped operations. SDK imports stay outside the domain. AWS integrations are compiled into a Linux ARM64 custom runtime package with four entry points selected by environment.

## Review and correction

```mermaid
stateDiagram-v2
  [*] --> OPEN
  OPEN --> UNDER_REVIEW: review current snapshot
  UNDER_REVIEW --> APPROVED: approve digest
  UNDER_REVIEW --> REJECTED: decline digest
  UNDER_REVIEW --> EXPIRED: 15 minutes elapsed
  APPROVED --> REMEDIATING: revalidate
  APPROVED --> EXPIRED: approval lapsed
  REMEDIATING --> EXPIRED: expired before mutation
  REMEDIATING --> RESOLVED: read back and verify
  APPROVED --> FAILED: drift or unavailable
  REMEDIATING --> FAILED: drift, error or bad postcondition
  UNDER_REVIEW --> FAILED: dependency retry limit
  FAILED --> OPEN: inspect again
  REJECTED --> OPEN: inspect again
  EXPIRED --> OPEN: inspect again
  RESOLVED --> OPEN: confirmed recurrence
```

A reviewer prepares a plan synchronously. The plan includes a snapshot hash, policy, action, revision, generation and deadline. Equal inputs yield an equal digest. The digest binds approval to one review generation and is neither a signature nor an authorization credential. A reviewer can prepare and approve the same plan. Enforcing two different people would require an additional rule.

Only the workflow runner may advance an approved plan. It verifies the approval, scope, applicable policy, expected resource revision and current snapshot. Approval lasts five minutes from the decision. Each successful boundary creates one audit entry. The synthetic mutation commits the resource and applied marker together. A later step inspects current state and requires a passing verdict at exactly the expected new resource version. If verification fails the change may already have committed. Investigate before reopening. No compensating rollback weakens security.

The local runner polls known demo tenants every 500 ms. The cloud dispatcher starts a Standard execution from the UNDER_REVIEW audit insert, with the digest as its name. The worker returns `wait`, `advance` or `done`. The state machine waits 20 seconds for human decisions, retries task errors twice with exponential backoff, attempts a failure record, and times out after 25 minutes. Terminal, missing-generation and stale-generation jobs cannot execute a correction. A successful Step Functions execution can mean rejection or expiry. The finding is authoritative.

## DynamoDB access patterns

Both tables use a string `pk` consisting of the authenticated synthetic account. The string `sk` selects a row or prefix. Each row stores a number `rev` and an allowlisted JSON `payload`. No scans or secondary indexes are needed.

| Table | Sort key | Operation |
|---|---|---|
| State | `R#<ARN>` | Scoped inventory read, revision condition, synthetic correction |
| State | `F#<id>` | Detail or account query. Includes workflow state, current plan and approval |
| State | `A#<id>#<12-digit revision>` | Conditional append and ordered audit history. Approval records survive reopening |
| Receipts | `E#<eventID>` | Dedupe and processed-event count |

A finding ID is the first 128 bits of SHA-256 over account, ARN and policy code. Updating a policy version alone does not split the identity. Existing unresolved findings retain their original evidence. An old unsupported policy cannot be executed. A new event can reopen a resolved finding when the violation recurs. Rejected and failed cases require explicit reopening.

The store reads consistently and follows DynamoDB query pages. Filtering, sorting and offset pagination happen in Go after fetching the tenant prefix. Metrics count rows on demand. Multiple reads do not form a point-in-time snapshot. This is a small sandbox design. For large tenants, shard high-volume event keys, add status/time indexes, use keyset pagination and materialize counters. Define retention before expiring receipts, because expiry reopens the dedupe window.

## Delivery and recovery

1. Validate one raw synthetic CloudTrail-compatible record or its EventBridge `detail`. Retain UTC time, event ID, operation, account, region, resource and a pseudonymous actor. A repeated event ID with different normalized content fails.
2. Read current inventory. Unknown inventory, region mismatch and out-of-scope resources do not execute. A policy may return unknown or unsupported without creating a finding. These outcomes are distinguishable in resource checks. A processed event with zero findings does not guarantee compliance.
3. Atomically check the observed resource version and write the receipt, new or reopened findings and their audit entries. On a race, retry the entire message. An acknowledgement lost after commit is safe to replay. A failed transaction leaves no receipt. See [DynamoDB transactions](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/transaction-apis.html).
4. SQS delivers at least once. The Lambda response lists failed message IDs only. A crash or timeout can redeliver the entire batch. A 20-second function timeout and 120-second visibility interval follow [AWS queue guidance](https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-configure.html). SQS redrives after five receives. EventBridge also sends exhausted target deliveries to the delivery DLQ.
5. A stream consumer exports typed audit data using a conditional S3 put. Repeated stream deliveries can repeat SDK calls. Execution names and conditional object writes absorb replays. See [stream delivery](https://docs.aws.amazon.com/lambda/latest/dg/with-ddb.html), [StartExecution](https://docs.aws.amazon.com/step-functions/latest/apireference/API_StartExecution.html) and [S3 conditional writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes.html).

**Remaining failures.** An outage can prevent failure recording. A stream batch can exhaust retries before export or orchestration. Its failure queue contains diagnostic metadata and may require recovery from the state table. Check the alarms, fix the dependency, match the finding revision and approval deadline, then redrive only reviewed synthetic inputs. Investigate stranded approvals and reconcile missing exports by audit key. There is no automated cloud repair job. S3 and Step Functions are eventually consistent side effects outside the ingestion transaction.

Local delivery uses a single worker, a 512-entry channel, three attempts and 80/160 ms waits. The local dead-letter buffer holds the latest 100 sanitized outcomes. Local counters and pending messages are volatile. An HTTP 202 means enqueued. After restart, resubmit fixtures and let receipts absorb replays. Persisted workflow recovery requires the local DynamoDB process to remain alive. The Compose database itself is in memory.
