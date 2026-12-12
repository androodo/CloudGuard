# Verification report

**Executed locally on December 11, 2026.** The test host was Windows 11 x64 with PowerShell 7.7.0, Node 22.13.1, npm 10.9.2, Go 1.27.5 and LLVM-MinGW UCRT x86_64 20261202. Chrome ran headlessly through Playwright. The database was a real DynamoDB Local 3.3.1 emulator, started as a standalone Java process with telemetry disabled. No AWS account, cloud services, credentials or paid APIs were used.

| Check | Observed result |
|---|---|
| Clean install and compilation | npm ci, TypeScript, Vite, Windows Go server, Linux ARM64 bootstrap and ZIP packaging succeeded |
| Go vet, normal and race runs | 15 top-level Go tests passed, including policy and lifecycle subtests. No skips in the recorded run |
| Transaction race | 12 simultaneous submissions produced one new finding and 11 replays. Five runners produced one resource change and six audit entries, in memory and against DynamoDB Local |
| Failure handling | Malformed records, redaction, conflicting IDs, partial SQS batch responses, bounded retries, timeouts before and after commit, replay after resolution and recurrence passed |
| Access and decisions | Tenant isolation, IAM role mapping, invalid digests, denial, expiration before and during inspection, rejection, reopening, drift, scope loss and postcondition failure passed |
| Infrastructure | Offline synthesis succeeded. Two Node tests validated the CDK constructs and emitted CloudFormation, including IAM checks and bounded workflow settings |
| Browser | One end-to-end Chrome scenario passed at desktop and mobile widths. It exercised real local HTTP and DynamoDB Local, including 403 denial, approval, read-back, audit, retries, rejection and reopening |
| PowerShell | Setup, start, seed, demo, stop and verification ran. The demo succeeded in memory and with DynamoDB Local |
| Read-only MCP | SDK test checked tool inventory, isolation, invalid ID and unknown mutation tool. A live stdio smoke test read six findings, six history entries and rejected approve |
| Dependency and secret checks | npm audit reported zero known vulnerabilities. Updated Go and x/sys after initial scan findings. Final govulncheck reported none. Gitleaks 8.30.1 scanned the staged project with redaction |
| Compose | `docker compose config --quiet` passed. Container startup was not tested because Docker Desktop's engine was unavailable |

## Reproduce from the project root

Start a dedicated local database as described in [the benchmark report](benchmark.md). Put a working 64-bit MinGW-w64 compiler on PATH for the race detector.

```powershell
.\scripts\Setup.ps1
.\scripts\Verify.ps1 -ExistingDatabase
go -C backend mod verify
node scripts/check-evidence.cjs
# With the two scanner executables on PATH
Push-Location backend
govulncheck -show verbose ./...
Pop-Location
gitleaks dir --redact --no-banner .
```

Use a clean checkout for directory scanning. The recorded local Git check used `gitleaks git --staged --redact --no-banner .` before the first commit. The Go scanner was v1.11.0. A new run can surface newer advisories. Successful scans do not prove the absence of security issues.

## Evidence

- [Verification output](../evidence/verification.txt), [Go scan](../evidence/govulncheck.txt), [PowerShell demo](../evidence/demo.txt), [CloudFormation](../evidence/CloudGuardSandbox.template.json)
- [Overview screenshot](../evidence/overview.png), [correction and history](../evidence/closed.png), [mobile screenshot](../evidence/mobile.png)
- [Method and raw benchmark data](benchmark.md)

## Boundaries

The queue and failure injector are local simulations. The SQS and IAM adapter tests use SDK-shaped events. No live EventBridge, SQS, API Gateway, Lambda, S3, IAM or Step Functions behavior was tested. The CDK design was not deployed. [GitHub Actions](https://github.com/androodo/CloudGuard/actions) now runs verification and publishes the standalone browser demo. All resource changes are synthetic. There is no real remediation adapter or LLM integration. See [the threat model](security.md) for limitations and [the runbook](sandbox.md) for a separately approved sandbox.

The first full secret scan flagged four S3Key values in the archived template. Each matched the same generated CDK Lambda asset name. The checked-in Gitleaks configuration requires both that template path and the exact ZIP object-name line. All other lines use the default rules.
