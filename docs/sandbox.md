# Optional AWS sandbox runbook

**No deployment was performed.** These steps require separate, explicit authorization for a named sandbox account, region, cost envelope, access roles and teardown. Local verification has no AWS dependency.

## Offline review

Run `.\scripts\Package.ps1` after setup. It builds an ARM64 Linux binary from Go, creates a ZIP with executable `bootstrap` permissions, runs a CDK App directly with no context providers, and validates the stack and `cdk.out/CloudGuardSandbox.template.json`. Inspect the resulting asset, IAM roles, trust policies, retained resources and alarms. Keep the asset alongside the cloud assembly. This check does not test deployed service behavior.

## Only in an authorized sandbox

1. Obtain an existing CDK-bootstrapped environment and a private execute-api VPC endpoint. Confirm available concurrency for four functions with two reserved slots each. Use distinct existing same-account role names with no IAM path. Limit role assumption and API invocation to approved users. Configure the endpoint policy and routing for the private REST API. See [private API requirements](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-private-apis.html) and [IAM invocation](https://docs.aws.amazon.com/apigateway/latest/developerguide/permissions.html).
2. Verify account, region, profile and permissions independently. Use an isolated profile. The following commands are illustrations for an approved operator. Replace all sample names. Review changes and security prompts. Never run against a production account.

```powershell
npx cdk diff CloudGuardSandbox --profile APPROVED_SANDBOX
npx cdk deploy CloudGuardSandbox --profile APPROVED_SANDBOX --require-approval any-change --parameters ExecuteApiEndpointId=vpce-REPLACE --parameters ViewerRole=REPLACE_VIEWER --parameters ReviewerRole=REPLACE_REVIEWER
```

3. Limit any test publisher to synthetic events on the sandbox default bus. Set source to `cloudguard.synthetic` and detail type to `Synthetic CloudTrail record`. Use the contents of `fixtures/s3.json` as detail, including account 111111111111. The transport account is the sandbox account. Only the fixture account and predefined ARNs are accepted. Never send real customer data or credentials. The target projection copies the first resource only. Publish one per record. An EventBridge delivery failure may contain the original payload.
4. From the approved endpoint, use an IAM-signed client to request `GET /sandbox/api/findings`. Test both roles. Have a human review and approve the precise digest. Check the Standard workflow, current resource status, journal and private audit object. The local dashboard and local seed endpoints are outside this deployment. Alarm actions and notifications must be configured separately.
5. Review SQS visibility and redrive counts, Lambda errors and concurrency, stream failure records, execution failures and timeouts. Do not infer real cloud correctness from the offline test suite.

## Cost and removal

SQS requests, EventBridge custom events, Lambda invocations and duration, DynamoDB reads, writes, backups, log ingestion, alarms, Step Functions transitions, API calls and versioned S3 storage may incur charges. A private endpoint and supporting network can incur standing charges. The stack uses an existing endpoint. A polling review may run for 15 minutes. Concurrent execution limits and a 25-minute workflow timeout limit activity, but do not enforce a spend cap. Stop publishing promptly and check costs with the sandbox owner.

For approved teardown, stop synthetic publishers, drain or account for pending work and failure queues, and record exact physical IDs of both tables and the audit bucket. Preserve required evidence before removing the stack.

```powershell
npx cdk destroy CloudGuardSandbox --profile APPROVED_SANDBOX
```

Confirm the deletion prompt only for the intended sandbox stack. The two tables and versioned bucket are retained deliberately. They may continue to incur charges. After independent retention approval, remove only those recorded CloudGuard resources including object versions and delete markers. Confirm retained backups, logs, CDK assets, related costs and stack deletion with the owner. Do not remove shared endpoints, roles, bootstrap resources or unrelated assets.
