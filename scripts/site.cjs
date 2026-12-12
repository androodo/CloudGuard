const { execFileSync: run } = require("node:child_process"),
  fs = require("node:fs");
run(
  process.execPath,
  [
    "node_modules/vite/bin/vite.js",
    "build",
    "web",
    "--base",
    "./",
    "--outDir",
    "../work/site",
    "--emptyOutDir",
  ],
  { env: { ...process.env, VITE_BROWSER_DEMO: "true" }, stdio: "inherit" },
);
const root = run("go", ["-C", "backend", "env", "GOROOT"], {
  encoding: "utf8",
}).trim();
fs.copyFileSync(root + "/lib/wasm/wasm_exec.js", "work/site/wasm_exec.js");
run(
  "go",
  [
    "-C",
    "backend",
    "build",
    "-trimpath",
    "-ldflags=-s -w",
    "-o",
    "../work/site/engine.wasm",
    "./cmd/browser",
  ],
  { env: { ...process.env, GOOS: "js", GOARCH: "wasm" }, stdio: "inherit" },
);
