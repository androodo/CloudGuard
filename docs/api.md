# HTTP API

The local origin is `http://127.0.0.1:8787`. The API prefix is `/api`. Responses are JSON. Domain objects use Go field names such as `ID`, `Policy.Severity`, `Plan.Digest` and `Signal.Actor`. Collection wrappers use lowercase keys. Dates are RFC 3339.

| Local bearer | Identity | Account | Access |
|---|---|---|---|
| `demo-viewer` | Alex | 111111111111 | Read |
| `demo-reviewer` | Mina | 111111111111 | Read, decide, seed |
| `demo-west` | Jordan | 222222222222 | Read, decide, seed |

These are public fixture identities. Selecting an account changes demo identity. Each request derives its partition from the identity. An explicit `account` parameter must match. No client header can override a cloud role. The cloud API uses IAM-signed requests and two configured assumed-role prefixes, both for synthetic account 111111111111. The React console targets the local API.

| Method | Path | Contract |
|---|---|---|
| GET | `/me` | Identity and local mode |
| GET | `/findings` | `items` and filtered `total`. Newest first. Optional `severity`, `status`, `resource` substring, `offset` 0–1000000 and `limit` 1–100, default 25 |
| GET | `/findings/{id}` | Finding, evidence, source signal, review plan, approval and revision |
| GET | `/findings/{id}/history` | Chronological audit entries for one finding |
| GET | `/resources?arn=...` | Versioned synthetic resource and current policy checks |
| GET | `/metrics` | Aggregate status, active severity, unique processed and total findings. Local mode adds queue counts |
| GET | `/policies` | Six versioned policies and recommendations |
| POST | `/findings/{id}/review` | Prepare current plan from OPEN. Empty body |
| POST | `/findings/{id}/approve` | Bind reviewer approval to `{"digest":"<32 lowercase hex>"}` |
| POST | `/findings/{id}/reject` | Same digest contract. Reject under review |
| POST | `/findings/{id}/reopen` | Reinspect a terminal case and require a current violation. Empty body |
| POST | `/seed` | Local only. Enqueue sample inventory signals, a replay and a missing-resource signal |
| POST | `/events` | Local only. Validate one synthetic event and enqueue it. Supply a fixture ARN already in inventory |

Decision endpoints return the updated finding. Approval is asynchronous. Follow history and poll detail until terminal. Only reviewer identities may POST. Errors are reduced to safe text. The API returns 400 for invalid input, 401 for missing authentication, 403 for forbidden operations or explicit partition mismatch, 404 for absent or cross-partition keys, 405 for other methods, 409 for state conflicts or uncertain inventory and 503 for internal dependency failures. Local enqueue returns 202. Bodies are bounded to 64 KiB.

## Example from PowerShell

```powershell
$api = 'http://127.0.0.1:8787/api'
$h = @{Authorization='Bearer demo-viewer'}
$page = Invoke-RestMethod "$api/findings?severity=HIGH&limit=10" -Headers $h
$id = $page.items[0].ID
Invoke-RestMethod "$api/findings/$id/history" -Headers $h
$arn = [uri]::EscapeDataString($page.items[0].Resource)
Invoke-RestMethod "$api/resources?arn=$arn" -Headers $h
```

Use [the demo script](../scripts/Demo.ps1) for the write sequence. [The S3 fixture](../fixtures/s3.json) replays the same signal on each seed. The parser supports one resource and a subset of CloudTrail event names. Standard CloudTrail log files containing a `Records` array must be split upstream. Never send real trails, access keys or session tokens.
