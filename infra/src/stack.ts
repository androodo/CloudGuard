import {
  App,
  Stack,
  Duration,
  RemovalPolicy,
  CfnParameter,
  CfnOutput,
  aws_dynamodb as db,
  aws_sqs as sqs,
  aws_iam as iam,
  aws_s3 as s3,
  aws_lambda as lambda,
  aws_lambda_event_sources as sources,
  aws_events as events,
  aws_events_targets as targets,
  aws_stepfunctions as sfn,
  aws_stepfunctions_tasks as tasks,
  aws_logs as logs,
  aws_cloudwatch as cw,
  aws_apigateway as gateway,
} from "aws-cdk-lib";

export class CloudGuard extends Stack {
  constructor(app: App, id = "CloudGuardSandbox") {
    super(app, id);
    const retention = RemovalPolicy.RETAIN;
    const table = (name: string, stream?: db.StreamViewType) =>
      new db.Table(this, name, {
        partitionKey: { name: "pk", type: db.AttributeType.STRING },
        sortKey: { name: "sk", type: db.AttributeType.STRING },
        billingMode: db.BillingMode.PAY_PER_REQUEST,
        encryption: db.TableEncryption.AWS_MANAGED,
        pointInTimeRecoverySpecification: { pointInTimeRecoveryEnabled: true },
        stream,
        removalPolicy: retention,
      });
    const state = table("State", db.StreamViewType.NEW_IMAGE),
      receipts = table("Receipts");
    const audit = new s3.Bucket(this, "Audit", {
      blockPublicAccess: s3.BlockPublicAccess.BLOCK_ALL,
      enforceSSL: true,
      encryption: s3.BucketEncryption.S3_MANAGED,
      objectOwnership: s3.ObjectOwnership.BUCKET_OWNER_ENFORCED,
      versioned: true,
      lifecycleRules: [
        {
          expiration: Duration.days(30),
          noncurrentVersionExpiration: Duration.days(7),
        },
      ],
      removalPolicy: retention,
    });
    const dead = (id: string) =>
      new sqs.Queue(this, id, {
        encryption: sqs.QueueEncryption.SQS_MANAGED,
        enforceSSL: true,
        retentionPeriod: Duration.days(14),
      });
    const dlq = dead("DeliveryFailures"),
      streamDLQ = dead("StreamFailures");
    const queue = new sqs.Queue(this, "IngestQueue", {
      encryption: sqs.QueueEncryption.SQS_MANAGED,
      enforceSSL: true,
      visibilityTimeout: Duration.seconds(120),
      deadLetterQueue: { queue: dlq, maxReceiveCount: 5 },
      retentionPeriod: Duration.days(2),
    });
    const rule = new events.Rule(this, "SandboxSignals", {
      eventPattern: {
        source: ["cloudguard.synthetic"],
        detailType: ["Synthetic CloudTrail record"],
        account: [this.account],
        detail: { recipientAccountId: ["111111111111"] },
      },
    });
    // Only allowlisted fields travel to the processing queue.
    const field = (name: string) =>
      events.EventField.fromPath("$.detail." + name);
    const message = events.RuleTargetInput.fromObject({
      eventVersion: field("eventVersion"),
      eventID: field("eventID"),
      eventTime: field("eventTime"),
      eventName: field("eventName"),
      eventSource: field("eventSource"),
      awsRegion: field("awsRegion"),
      recipientAccountId: field("recipientAccountId"),
      userIdentity: {
        type: field("userIdentity.type"),
        principalId: field("userIdentity.principalId"),
      },
      resources: [
        {
          ARN: field("resources[0].ARN"),
          accountId: field("resources[0].accountId"),
        },
      ],
    });
    rule.addTarget(
      new targets.SqsQueue(queue, {
        message,
        deadLetterQueue: dlq,
        retryAttempts: 3,
        maxEventAge: Duration.hours(1),
      }),
    );
    const logGroup = (name: string) =>
      new logs.LogGroup(this, name + "Logs", {
        retention: logs.RetentionDays.TWO_WEEKS,
        removalPolicy: RemovalPolicy.DESTROY,
      });
    const alarm = (name: string, metric: cw.IMetric) =>
      new cw.Alarm(this, name, {
        metric,
        threshold: 1,
        evaluationPeriods: 1,
        treatMissingData: cw.TreatMissingData.NOT_BREACHING,
      });
    const fn = (
      name: string,
      handler: string,
      environment: Record<string, string>,
    ) => {
      const role = new iam.Role(this, name + "Role", {
        assumedBy: new iam.ServicePrincipal("lambda.amazonaws.com"),
      });
      const group = logGroup(name);
      group.grantWrite(role);
      const f = new lambda.Function(this, name, {
        runtime: lambda.Runtime.PROVIDED_AL2023,
        architecture: lambda.Architecture.ARM_64,
        handler: "bootstrap",
        code: lambda.Code.fromAsset("work/lambda.zip"),
        role,
        logGroup: group,
        environment: { HANDLER: handler, ...environment },
        memorySize: 256,
        timeout: Duration.seconds(20),
        reservedConcurrentExecutions: 2,
      });
      alarm(
        name + "Errors",
        f.metricErrors({ period: Duration.minutes(5), statistic: "sum" }),
      );
      return f;
    };
    const stateEnv = { STATE: state.tableName, EVENTS: receipts.tableName };
    const worker = fn("Worker", "step", { STATE: state.tableName });
    const ingest = fn("Consumer", "ingest", stateEnv);
    ingest.addEventSource(
      new sources.SqsEventSource(queue, {
        batchSize: 5,
        reportBatchItemFailures: true,
        maxConcurrency: 2,
      }),
    );
    const task = (id: string, fail = false) => {
      const step = new tasks.LambdaInvoke(this, id, {
        lambdaFunction: worker,
        payloadResponseOnly: true,
        retryOnServiceExceptions: false,
        payload: fail
          ? sfn.TaskInput.fromObject({
              Account: sfn.JsonPath.stringAt("$.Account"),
              ID: sfn.JsonPath.stringAt("$.ID"),
              Digest: sfn.JsonPath.stringAt("$.Digest"),
              Fail: true,
            })
          : undefined,
        resultPath: "$.outcome",
      });
      step.addRetry({
        errors: ["States.ALL"],
        interval: Duration.seconds(2),
        backoffRate: 2,
        maxAttempts: 2,
      });
      return step;
    };
    const tick = task("Inspect approval, apply or verify");
    const wait = new sfn.Wait(this, "Await human decision", {
      time: sfn.WaitTime.duration(Duration.seconds(20)),
    });
    const complete = new sfn.Succeed(this, "Decision persisted");
    const abort = task("Record dependency failure", true);
    tick.addCatch(abort, { resultPath: "$.fault" });
    abort.next(new sfn.Fail(this, "Retry limit reached"));
    tick.next(
      new sfn.Choice(this, "Next boundary")
        .when(sfn.Condition.stringEquals("$.outcome", "wait"), wait)
        .when(sfn.Condition.stringEquals("$.outcome", "advance"), tick)
        .when(sfn.Condition.stringEquals("$.outcome", "done"), complete)
        .otherwise(abort),
    );
    wait.next(tick);
    const machine = new sfn.StateMachine(this, "Correction", {
      definitionBody: sfn.DefinitionBody.fromChainable(tick),
      timeout: Duration.minutes(25),
      logs: {
        destination: logGroup("Workflow"),
        level: sfn.LogLevel.ERROR,
        includeExecutionData: false,
      },
    });
    const dispatch = fn("Dispatch", "dispatch", {
      MACHINE: machine.stateMachineArn,
      AUDIT: audit.bucketName,
    });
    machine.grantStartExecution(dispatch);
    dispatch.addToRolePolicy(
      new iam.PolicyStatement({
        actions: ["s3:PutObject"],
        resources: [audit.arnForObjects("audit/111111111111/*")],
      }),
    );
    dispatch.addEventSource(
      new sources.DynamoEventSource(state, {
        startingPosition: lambda.StartingPosition.TRIM_HORIZON,
        batchSize: 10,
        bisectBatchOnError: true,
        retryAttempts: 3,
        maxRecordAge: Duration.hours(2),
        onFailure: new sources.SqsDlq(streamDLQ),
        filters: [
          lambda.FilterCriteria.filter({
            eventName: lambda.FilterRule.isEqual("INSERT"),
            dynamodb: {
              Keys: { sk: { S: lambda.FilterRule.beginsWith("A#") } },
            },
          }),
        ],
      }),
    );
    const vpce = new CfnParameter(this, "ExecuteApiEndpointId", {
      allowedPattern: "vpce-[0-9a-f]{8,17}",
      description: "Existing private execute-api VPC endpoint",
    });
    const principal = (id: string) =>
      new CfnParameter(this, id + "Role", {
        allowedPattern: "[A-Za-z0-9_+=,.@-]{1,64}",
        description: "Existing same-account role name without path",
      }).valueAsString;
    const reviewer = principal("Reviewer"),
      viewer = principal("Viewer");
    const prefix = (name: string) =>
      "arn:" +
      this.partition +
      ":sts::" +
      this.account +
      ":assumed-role/" +
      name +
      "/";
    const api = fn("Api", "api", {
      ...stateEnv,
      REVIEWER_PREFIX: prefix(reviewer),
      VIEWER_PREFIX: prefix(viewer),
    });
    const rest = new gateway.RestApi(this, "PrivateAPI", {
      cloudWatchRole: false,
      endpointTypes: [gateway.EndpointType.PRIVATE],
      defaultMethodOptions: {
        authorizationType: gateway.AuthorizationType.IAM,
      },
      deployOptions: {
        stageName: "sandbox",
        throttlingRateLimit: 5,
        throttlingBurstLimit: 10,
      },
      policy: new iam.PolicyDocument({
        statements: [
          new iam.PolicyStatement({
            principals: [reviewer, viewer].map(
              (n) =>
                new iam.ArnPrincipal(
                  "arn:" +
                    this.partition +
                    ":iam::" +
                    this.account +
                    ":role/" +
                    n,
                ),
            ),
            actions: ["execute-api:Invoke"],
            resources: ["execute-api:/*"],
            conditions: {
              StringEquals: { "aws:SourceVpce": vpce.valueAsString },
            },
          }),
        ],
      }),
    });
    const route = rest.root.addResource("api").addResource("{proxy+}");
    for (const verb of ["GET", "POST"])
      route.addMethod(
        verb,
        new gateway.LambdaIntegration(api, { allowTestInvoke: false }),
        { authorizationType: gateway.AuthorizationType.IAM },
      );
    const allow = (f: lambda.Function, t: db.Table, actions: string[]) =>
      f.addToRolePolicy(
        new iam.PolicyStatement({
          resources: [t.tableArn],
          actions: actions.map((a) => "dynamodb:" + a),
          conditions: {
            "ForAllValues:StringEquals": {
              "dynamodb:LeadingKeys": ["111111111111"],
            },
          },
        }),
      );
    for (const f of [ingest, worker, api])
      allow(f, state, [
        "GetItem",
        "ConditionCheckItem",
        "PutItem",
        ...(f === api ? ["Query"] : []),
      ]);
    allow(ingest, receipts, ["GetItem", "PutItem"]);
    allow(api, receipts, ["Query"]);
    alarm(
      "DeliveryAlarm",
      dlq.metricApproximateNumberOfMessagesVisible({ statistic: "Maximum" }),
    );
    alarm(
      "ExportAlarm",
      streamDLQ.metricApproximateNumberOfMessagesVisible({
        statistic: "Maximum",
      }),
    );
    alarm("WorkflowAlarm", machine.metricFailed());
    alarm("TimeoutAlarm", machine.metricTimedOut());
    new CfnOutput(this, "AuditBucket", { value: audit.bucketName });
  }
}
