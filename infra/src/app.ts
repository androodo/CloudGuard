import { App } from "aws-cdk-lib";
import { CloudGuard } from "./stack";
const app = new App({
  outdir: process.env.CDK_OUTDIR || "cdk.out",
  context: { "aws:cdk:enable-path-metadata": false },
});
const stack = new CloudGuard(app);
const assembly = app.synth();
console.log(
  "Synthesized",
  assembly.getStackArtifact(stack.artifactId).templateFile,
  "in",
  assembly.directory,
);
