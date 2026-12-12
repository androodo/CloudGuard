# CloudGuard

[**Launch interactive demo**](https://androodo.github.io/CloudGuard/) · [Watch the 32-second walkthrough](https://raw.githubusercontent.com/androodo/CloudGuard/main/docs/CloudGuard-demo.mp4) · [CI results](https://github.com/androodo/CloudGuard/actions/workflows/ci.yml)

Choose **Open S3 finding → Review plan → Approve correction**. Watch the current check turn to **pass**, then open **Event processing** to see duplicate and failure handling. Use **Reset demo** to start over.

GitHub Pages serves static files. The Go policy engine, API and workflow run via WebAssembly in an isolated browser tab using an in-memory store. Reloading discards changes. No sign-in or AWS account is needed. The local DynamoDB mode below exercises database transactions.

To reproduce the hosted build after setup, run `node scripts/site.cjs` and `node scripts/test-site.cjs`. Pass the public URL as the test script's first argument to verify a deployment.

CloudGuard turns a synthetic CloudTrail signal into a reviewed, verified correction. A Go worker inspects current resource state, a reviewer approves a specific plan in a React console, and a second read confirms the result. A DynamoDB transaction prevents duplicate events or competing workers from applying the same correction twice.

**All resources and identities in the demo are synthetic.** Local development uses loopback addresses, a bounded queue and either DynamoDB Local or Go memory. The optional AWS stack also manipulates only synthetic records. It has been synthesized and tested offline. Only the browser demo deploys from main.

![CloudGuard security overview](evidence/overview.png)

## Start on Windows

Use PowerShell 7.3+, Node 22 with npm, Go 1.27.5 or a Go installation with automatic toolchain selection, and Docker Desktop running Linux containers for database mode. Chrome is used by the Windows browser test. Initial setup downloads public software dependencies. No AWS profile is needed.

```powershell
Set-Location 'C:\My CS Projects\CloudGuard'
.\scripts\Setup.ps1
.\scripts\Start.ps1
```

Open [the local console](http://127.0.0.1:8787). Start runs in the foreground. It seeds two accounts by default. Use `.\scripts\Start.ps1 -Memory` when Docker is unavailable. This mode exercises the same engine with ephemeral storage. Use `-ExistingDatabase` for an already running, dedicated DynamoDB Local on port 18743. Stop with Ctrl+C and run `.\scripts\Stop.ps1` to stop the project database, or run the stop script in another terminal.

### Five-minute walkthrough

1. In **Media sandbox**, locate **Public access protection disabled**. Seven distinct receipts yield six findings, including one S3 protection finding. The clean bucket generates no finding.
2. Open the finding, read the ARN and observed evidence, and choose **Review plan**. Read the digest and deadline. Close the panel and select Alex, the viewer. The finding is visible but cannot be approved.
3. Select Mina, the reviewer, reopen the same panel and choose **Approve correction**. Wait for **Correction verified**. The live check changes to `pass`. The six journal entries include approval, revalidation, one synthetic update and verification.
4. Select **Event processing**. The repeated signal counted as a duplicate. An unregistered bucket caused two retries and one dead letter. Switch to Edge sandbox to see a different partition.

For an automated run start **one fresh instance** with `.\scripts\Start.ps1 -Fresh -Empty`, or use `-Memory -Empty`. In a second terminal run `.\scripts\Demo.ps1`. This scripted demonstration uses both public demo identities, asserts an HTTP 403, then approves and verifies the synthetic correction. It does not grant unattended cloud approval. `Seed.ps1` alone submits fixtures without deciding anything. Repeated seeding intentionally reuses event IDs. It will not undo a correction.

## Verify

Stop the running demo before rebuilding its Windows executable. With the dependencies installed, run the following from the repo root.

```powershell
.\scripts\Verify.ps1
.\scripts\Benchmark.ps1
.\scripts\Stop.ps1
```

Verify starts the scoped Compose service by default. Use `-ExistingDatabase` to reuse a dedicated test emulator. It runs vet, Go tests, the race detector when a 64-bit MinGW-w64 compiler is available, the production UI build, Linux ARM64 packaging, offline CDK synthesis, assertions on the stack and actual template, Playwright, npm audit and a measured workload. Integration tests require `CG_DDB_PORT=18743` when running Go tests directly. [The CI workflow](.github/workflows/ci.yml) also runs govulncheck and Gitleaks. It never deploys.

## Project map

| Need | Start here |
|---|---|
| Understand processing, storage and recovery | [Architecture and access patterns](docs/architecture.md) |
| Inspect HTTP requests and auth | [API](docs/api.md) and [fixture](fixtures/s3.json) |
| Review the safety boundary | [Threat model and policy limits](docs/security.md) |
| Evaluate AWS packaging and costs | [Sandbox runbook](docs/sandbox.md) |
| Check actual results | [Verification report](docs/verification.md) and [benchmark report](docs/benchmark.md) |
| Read implementation | [Core Go](backend/internal/core), [SDK adapter](backend/internal/store/dynamo.go), [handlers](backend/cmd/lambda), [CDK](infra/src/stack.ts), [React](web/src) |

## Optional viewer tools

With the local API running, configure a stdio MCP client to launch `go` with arguments `-C`, the absolute path to `backend`, `run`, `./cmd/mcp`. Alternatively build `go -C backend build -o ../work/cloudguard-mcp.exe ./cmd/mcp` and launch that binary directly. No API key, model service or external connection is needed at runtime. The [Go MCP SDK](https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk/mcp) server offers `findings` with an optional offset, `policies`, and `history` with a finding ID. It uses the fixed local viewer and rejects redirects. Do not expose the local demo to other people. No LLM is in the decision path.
