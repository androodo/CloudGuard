import { test } from "node:test";
import assert from "node:assert/strict";
import { App } from "aws-cdk-lib";
import { Template, Match } from "aws-cdk-lib/assertions";
import { CloudGuard } from "./stack";
import { readFileSync } from "node:fs";

function verify(t: Template) {
  t.resourceCountIs("AWS::Lambda::Function", 4);
  t.resourceCountIs("AWS::DynamoDB::Table", 2);
  t.resourceCountIs("AWS::SQS::Queue", 3);
  t.resourceCountIs("AWS::CloudWatch::Alarm", 8);
  t.resourceCountIs("AWS::Logs::LogGroup", 5);
  t.allResourcesProperties("AWS::Logs::LogGroup", { RetentionInDays: 14 });
  t.allResourcesProperties("AWS::Lambda::Function", {
    Runtime: "provided.al2023",
    Timeout: 20,
    ReservedConcurrentExecutions: 2,
    Architectures: ["arm64"],
  });
  t.allResourcesProperties("AWS::DynamoDB::Table", {
    SSESpecification: { SSEEnabled: true },
    BillingMode: "PAY_PER_REQUEST",
  });
  t.allResourcesProperties("AWS::SQS::Queue", { SqsManagedSseEnabled: true });
  t.hasResourceProperties("AWS::SQS::Queue", {
    VisibilityTimeout: 120,
    RedrivePolicy: { maxReceiveCount: 5 },
  });
  t.hasResourceProperties("AWS::Events::Rule", {
    EventPattern: {
      source: ["cloudguard.synthetic"],
      "detail-type": ["Synthetic CloudTrail record"],
    },
  });
  t.hasResourceProperties("AWS::Lambda::EventSourceMapping", {
    FunctionResponseTypes: ["ReportBatchItemFailures"],
    BatchSize: 5,
  });
  t.hasResourceProperties("AWS::Lambda::EventSourceMapping", {
    StartingPosition: "TRIM_HORIZON",
    MaximumRetryAttempts: 3,
    DestinationConfig: { OnFailure: Match.anyValue() },
  });
  t.hasResourceProperties("AWS::S3::Bucket", {
    PublicAccessBlockConfiguration: {
      BlockPublicAcls: true,
      BlockPublicPolicy: true,
      IgnorePublicAcls: true,
      RestrictPublicBuckets: true,
    },
    BucketEncryption: Match.anyValue(),
    VersioningConfiguration: { Status: "Enabled" },
  });
  t.allResourcesProperties("AWS::ApiGateway::Method", {
    AuthorizationType: "AWS_IAM",
  });
  t.hasResourceProperties("AWS::ApiGateway::RestApi", {
    EndpointConfiguration: { Types: ["PRIVATE"] },
    Policy: Match.anyValue(),
  });
  t.resourceCountIs("AWS::StepFunctions::StateMachine", 1);
  const projection = Object.values(t.findResources("AWS::Events::Rule"))[0]
    .Properties.Targets[0].InputTransformer;
  assert.ok(projection.InputTemplate.includes("eventID"));
  assert.doesNotMatch(
    JSON.stringify(projection),
    /requestParameters|accessKeyId|sessionToken/,
  );
  const sm = Object.values(
    t.findResources("AWS::StepFunctions::StateMachine"),
  )[0].Properties;
  const asl = JSON.parse(
    sm.DefinitionString["Fn::Join"][1]
      .map((s: unknown) => (typeof s === "string" ? s : "WorkerArn"))
      .join(""),
  );
  assert.equal(asl.TimeoutSeconds, 1500);
  assert.equal(asl.States["Await human decision"].Seconds, 20);
  assert.equal(asl.States[asl.StartAt].Retry[0].MaxAttempts, 2);
  assert.equal(
    asl.States[asl.StartAt].Catch[0].Next,
    "Record dependency failure",
  );
  assert.equal(sm.LoggingConfiguration.IncludeExecutionData, false);
  for (const policy of Object.values(t.findResources("AWS::IAM::Policy"))) {
    for (const s of policy.Properties.PolicyDocument.Statement) {
      for (const action of [s.Action].flat()) {
        assert.doesNotMatch(
          action,
          /[*]|^(ec2|iam|cloudtrail):|^(s3:Delete|dynamodb:Delete)/,
        );
        if (s.Resource === "*")
          assert.match(action, /^(logs:|dynamodb:ListStreams)/);
        if (
          /^dynamodb:(GetItem|PutItem|Query|ConditionCheckItem)$/.test(action)
        )
          assert.deepEqual(
            s.Condition["ForAllValues:StringEquals"]["dynamodb:LeadingKeys"],
            ["111111111111"],
          );
      }
    }
  }
}
test("CDK constructs", () =>
  verify(Template.fromStack(new CloudGuard(new App()))));
test("emitted CloudFormation artifact", () =>
  verify(
    Template.fromJSON(
      JSON.parse(
        readFileSync("cdk.out/CloudGuardSandbox.template.json", "utf8"),
      ),
    ),
  ));
