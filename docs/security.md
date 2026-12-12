# Threat model and policy scope

## What is protected

The protected state is the relationship between a finding, the correct tenant, a reviewed resource snapshot, an explicit decision and the observed outcome. The local host, demo fixtures, database administrator, service code and cloud deployment operator are trusted. Events, HTTP parameters, actor strings and model tool inputs are untrusted.

| Risk | Control | Residual exposure |
|---|---|---|
| Forged event claims a resource is unsafe | Parse typed fields, validate tenant, operation and ARN, then inspect a known resource | Synthetic inventory is an input, not a live inventory service. A compromised inventory writer can falsify observations |
| Event replay or lost response | Conditional receipt and finding transaction, stable identity, payload comparison | No TTL. Continued growth requires retention planning |
| Tenant confusion | Account comes from the authenticated principal. Partition keys and service checks use it. Cross-tenant lookup returns 404 | Local tokens are deliberately public. All demo identities can be selected by anyone on the machine |
| Unauthorized correction | Reviewer-only decisions, exact digest, closed action set, expiry checks, revalidation and conditional resource revision | Review and approval need not be performed by different people. Time is checked by the process before submitting the transaction |
| Competing workers, crash after mutation | State marker, resource and journal update atomically, followed by a separate verified read | A failed postcondition may require reconciliation of an already committed change. Real service calls would need their own idempotency mechanism |
| Data leakage | Typed event projection, actor hash, safe error messages, private audit prefix, no arbitrary inputs in durable application data | ARN, account, team name and stable hashes can still be identifying. Transport queues and target failure records are sensitive |
| History tampering | Application only appends conditionally to new journal keys. Export uses conditional writes and bucket versioning | Administrators and principals with direct table rights can modify records. This is not a cryptographically immutable log |
| Local browser abuse | Loopback listener, Host validation, no cross-origin permission, bearer header and restrictive content policy | Local malware or a different service on the same port remains in scope for host protection. Never forward the ports |
| Model prompt injection | Fixed GET routes, viewer credentials, strict ID validation, bounded response, no redirects or supplied URLs | Treat returned text as data. Do not grant a model another tool with approval credentials |
| Backlog or poisoned delivery | Body limits, bounded retries, separate failure destinations, memory and concurrency limits | No automatic replay or notification subscription. Alarms require someone to monitor them |

In cloud mode, use different, narrowly trusted same-account viewer and reviewer roles. API Gateway IAM authentication and the Lambda role mapping are both required. A person who can invoke a Lambda directly can bypass its transport assumptions. Do not grant direct invoke, StartExecution, table writes or PassRole to demo users. Workload IAM roles have separate permissions. Review the generated policies for the actual target environment.

## Policy interpretation

All six detectors are version 1.0. The model is deliberately small. `pass` means this check succeeded on this representation. `unknown` means insufficient information, and `unsupported` means the modeled resource or policy does not apply. Neither unknown nor unsupported is eligible for remediation.

| Code | Trigger and evidence | Synthetic correction and limits |
|---|---|---|
| S3-01 | Incomplete bucket public access block | Set modeled protection true. A missing block alone does not establish public object access |
| IAM-01 | Unconditional Allow with wildcard action and wildcard resource | Remove the offending statement. Conditions and denies return unknown. No effective-permission, boundary or SCP evaluation |
| NET-01 | IPv4 or IPv6 world ingress for TCP 22, 3389 or all protocols | Remove the matching rules. No route or host reachability analysis |
| LOG-01 | Logging and destination baseline check is false | Restore aggregate baseline. No real trail lookup, history or destination validation |
| ENC-01 | Required modeled bucket or volume encryption is absent | Set baseline true. Real key configuration and data migration are outside scope |
| TAG-01 | Empty security owner on a supported resource | Assign security-triage. An unknown owner is distinct from a confirmed empty tag |

Only the synthetic executor exists. There is no shell execution interface, real resource modification, autonomous approval, paid AI service, real CloudTrail collection, attack simulation or externally hosted dashboard. The cloud stack is an integration design for an approved sandbox. Production adoption would need an authoritative inventory, identity federation and separation of duties, greater policy coverage, load testing, notification routing, evidence retention and operational recovery drills.
