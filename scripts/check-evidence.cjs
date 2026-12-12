const fs = require("node:fs");
const assert = require("node:assert/strict");
const supplied = process.argv.slice(2);
const files = supplied.length
  ? supplied
  : fs
      .readdirSync("evidence")
      .filter((f) => f.endsWith(".jsonl"))
      .map((f) => "evidence/" + f);
assert(files.length > 0);
for (const file of files) {
  const rows = fs
    .readFileSync(file, "utf8")
    .trim()
    .split(/\r?\n/)
    .map((line) => JSON.parse(line));
  const s = rows.pop();
  assert.equal(s.Deliveries, rows.length);
  assert.equal(rows.length % 12, 0);
  const groups = rows.length / 12;
  const samples = rows.map((r) => r.LatencyUS).sort((a, b) => a - b);
  for (const pct of [50, 95, 99])
    assert.equal(
      s["P" + pct + "us"],
      samples[Math.ceil((pct / 100) * rows.length) - 1],
    );
  const count = (fn) => rows.filter(fn).length;
  assert.equal(
    s.Duplicates,
    count((r) => r.Duplicate),
  );
  assert.equal(
    s.Recovered,
    count((r) => r.Class === "transient" && r.Attempts === 3 && !r.Dead),
  );
  assert.equal(
    s.Retries,
    rows.reduce((n, r) => n + r.Attempts - 1, 0),
  );
  assert.equal(
    s.Created,
    rows.reduce((n, r) => n + r.Created, 0),
  );
  assert.equal(
    s.DeadLetters,
    count((r) => r.Dead),
  );
  assert.equal(
    count((r) => r.Dead && r.Reason === "schema"),
    groups,
  );
  assert.equal(
    count((r) => r.Dead && r.Reason === "dependency"),
    groups,
  );
  assert.equal(
    count((r) => r.Expected !== "" && r.Created === 1),
    s.TP,
  );
  assert.equal(
    count((r) => r.Class === "clean" && !r.Created && !r.Dead),
    s.TN,
  );
  assert.deepEqual(
    [s.TP, s.TN, s.FP, s.FN, s.Recovered, s.Duplicates, s.Retries],
    [groups * 7, groups * 2, 0, 0, groups, groups, groups * 6],
  );
  assert(Math.abs(rows.length / s.Seconds - s.Throughput) < 0.000001);
  console.log(file, rows.length, "deliveries verified");
}
