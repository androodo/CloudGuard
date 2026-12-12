import {
  useCallback,
  useEffect,
  useState,
  useRef,
  type ReactNode,
} from "react";
import { createRoot } from "react-dom/client";
import {
  ShieldCheck,
  LayoutDashboard,
  BookOpen,
  Activity,
  ChevronDown,
  ChevronRight,
  Search,
  RefreshCw,
  Box,
  KeyRound,
  Network,
  HardDrive,
  ScrollText,
  Tag,
  TriangleAlert,
  Hourglass,
  CheckCircle2,
  ArrowRight,
  X,
  Cloud,
  Database,
  LockKeyhole,
  UserRound,
  CalendarClock,
  Layers3,
} from "lucide-react";
import "@fontsource-variable/inter/index.css";
import "./style.css";

type Policy = {
  Title: string;
  Action: string;
  Recommendation: string;
  Severity: string;
  Code: string;
  Version: string;
};
type Finding = {
  ID: string;
  Status: string;
  Resource: string;
  Owner: string;
  Detected: string;
  Updated: string;
  Evidence: string;
  Policy: Policy;
  Region: string;
  Signal: { Actor: string; Operation: string };
  Plan: { Action: string; Digest: string; Expires: string } | null;
};
type Entry = {
  ID: string;
  Actor: string;
  To: string;
  Message: string;
  At: string;
};
type Metrics = {
  total: number;
  processed: number;
  queue: {
    Duplicates: number;
    Retries: number;
    DeadLetters: number;
    Deliveries: number;
    LastFailure: string;
  };
  severity: Record<string, number>;
  states: Record<string, number>;
};
const levels = ["CRITICAL", "HIGH", "MEDIUM", "LOW"];
const stages = [
  "OPEN",
  "UNDER_REVIEW",
  "APPROVED",
  "REMEDIATING",
  "RESOLVED",
  "REJECTED",
  "FAILED",
  "EXPIRED",
];
const icon: Record<string, typeof Box> = {
  S3: Database,
  IAM: KeyRound,
  NET: Network,
  LOG: ScrollText,
  ENC: HardDrive,
  TAG: Tag,
};
const name = (s: string) =>
  s.charAt(0) + s.slice(1).toLowerCase().replaceAll("_", " ");
const time = (s: string) =>
  new Date(s).toLocaleString("en-US", {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    second: "2-digit",
  });
const resource = (s: string) => s.split(/[:/]/).pop();
function Badge({ value }: { value: string }) {
  return (
    <span className={"badge " + value}>
      <i />
      {name(value)}
    </span>
  );
}
function Mark({ p }: { p: Policy }) {
  const key = p.Code.split("-")[0],
    Icon = icon[key] || Box;
  return (
    <span className={"mark " + key}>
      <Icon size={18} />
    </span>
  );
}
function Select({
  label,
  value,
  change,
  children,
}: {
  label: string;
  value: string;
  change: (s: string) => void;
  children: ReactNode;
}) {
  return (
    <label className="select">
      <select
        aria-label={label}
        value={value}
        onChange={(e) => change(e.target.value)}
      >
        {children}
      </select>
      <ChevronDown size={14} />
    </label>
  );
}
import { hosted, start } from "./browser";
async function request<T>(
  key: string,
  path: string,
  body?: object,
): Promise<T> {
  if (hosted) {
    const response = window.cloudGuard(
      key,
      path,
      body ? JSON.stringify(body) : "",
    );
    const data = JSON.parse(response.body);
    if (response.status >= 400) throw Error(data.error);
    return data;
  }
  const result = await fetch("/api/" + path, {
    method: body ? "POST" : "GET",
    headers: {
      Authorization: "Bearer demo-" + key,
      "Content-Type": "application/json",
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await result.json();
  if (!result.ok) throw Error(data.error || "Request failed");
  return data;
}
function Overview({ m }: { m: Metrics }) {
  const active = levels.reduce((n, k) => n + (m.severity[k] || 0), 0);
  return (
    <section className="stats">
      <article>
        <div className="label">
          <TriangleAlert size={16} />
          Active findings
        </div>
        <strong>{active}</strong>
        <div className="muted">
          {m.total} total · {m.states.RESOLVED || 0} resolved
        </div>
      </article>
      <article>
        <div className="label">
          <Layers3 size={16} />
          Active by severity
        </div>
        <div className="distribution">
          {levels.map((k) => (
            <i key={k} className={k} style={{ flex: m.severity[k] || 0 }} />
          ))}
        </div>
        <div className="legend">
          {levels.map((k) => (
            <span key={k} className={k}>
              <i />
              {name(k)} <b>{m.severity[k] || 0}</b>
            </span>
          ))}
        </div>
      </article>
      <article>
        <div className="label">
          <Hourglass size={16} />
          Awaiting approval
        </div>
        <strong>{m.states.UNDER_REVIEW || 0}</strong>
        <div className="muted">
          {(m.states.REMEDIATING || 0) + (m.states.APPROVED || 0)} in progress
        </div>
      </article>
      <article>
        <div className="label">
          <Activity size={16} />
          Events processed
        </div>
        <strong>{m.processed}</strong>
        <div className="muted">
          {m.queue.Duplicates} duplicate · {m.queue.DeadLetters} dead-lettered
        </div>
      </article>
    </section>
  );
}
function App() {
  const [key, setKey] = useState("reviewer"),
    [page, setPage] = useState("Overview");
  const [query, setQuery] = useState(""),
    [severity, setSeverity] = useState(""),
    [status, setStatus] = useState(""),
    [offset, setOffset] = useState(0);
  const [metrics, setMetrics] = useState<Metrics>(),
    [rows, setRows] = useState<Finding[]>([]),
    [total, setTotal] = useState(0);
  const [selected, setSelected] = useState(""),
    [detail, setDetail] = useState<Finding>(),
    [history, setHistory] = useState<Entry[]>([]),
    [checks, setChecks] = useState<Record<string, string>>({});
  const [catalog, setCatalog] = useState<Policy[]>([]),
    [error, setError] = useState(""),
    [actionError, setActionError] = useState(""),
    [busy, setBusy] = useState(false),
    [refreshing, setRefreshing] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const seq = useRef(0);
  const refresh = useCallback(async () => {
    const ticket = ++seq.current;
    const params = new URLSearchParams({
      resource: query,
      severity,
      status,
      offset: String(offset),
      limit: "10",
    });
    try {
      const [m, list] = await Promise.all([
        request<Metrics>(key, "metrics"),
        request<{ items: Finding[]; total: number }>(key, "findings?" + params),
      ]);
      if (ticket !== seq.current) return;
      setMetrics(m);
      setRows(list.items);
      setTotal(list.total);
      if (selected) {
        const path = "findings/" + selected;
        const [f, h] = await Promise.all([
          request<Finding>(key, path),
          request<Entry[]>(key, path + "/history"),
        ]);
        const r = await request<{ checks: Record<string, string> }>(
          key,
          "resources?arn=" + encodeURIComponent(f.Resource),
        );
        if (ticket !== seq.current) return;
        setDetail(f);
        setHistory(h);
        setChecks(r.checks);
      }
      if (page === "Policies") {
        const p = await request<Policy[]>(key, "policies");
        if (ticket !== seq.current) return;
        setCatalog(p);
      }
      setError("");
    } catch (e) {
      if (ticket === seq.current) setError((e as Error).message);
    }
  }, [key, page, query, severity, status, offset, selected]);
  useEffect(() => {
    void refresh();
    const h = setInterval(refresh, 2500);
    return () => {
      seq.current++;
      clearInterval(h);
    };
  }, [refresh]);
  useEffect(() => {
    if (detail && selected && !dialog.current?.open)
      dialog.current?.showModal();
  }, [selected, detail]);
  function close() {
    dialog.current?.close();
    setSelected("");
    setDetail(undefined);
    setHistory([]);
    setActionError("");
  }
  function changeIdentity(value: string) {
    seq.current++;
    close();
    setMetrics(undefined);
    setRows([]);
    setOffset(0);
    setKey(value);
    setQuery("");
    setSeverity("");
    setStatus("");
  }
  async function action(verb: string) {
    if (!detail) return;
    setBusy(true);
    setActionError("");
    try {
      await request(key, "findings/" + detail.ID + "/" + verb, {
        digest: detail.Plan?.Digest,
      });
      await refresh();
    } catch (e) {
      setActionError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const other = key === "west";
  return (
    <>
      <header>
        <div className="wrap top">
          <div className="brand">
            <span>
              <ShieldCheck size={23} />
            </span>
            CloudGuard
          </div>
          <nav>
            {["Overview", "Event processing", "Policies"].map((item, i) => {
              const Icon = [LayoutDashboard, Activity, BookOpen][i];
              return (
                <button
                  key={item}
                  aria-pressed={page === item}
                  onClick={() => setPage(item)}
                >
                  <Icon size={16} />
                  {item}
                </button>
              );
            })}
          </nav>
          <div className="identity">
            <span className="avatar">
              <UserRound size={17} />
            </span>
            <Select label="Demo identity" value={key} change={changeIdentity}>
              <option value="reviewer">Mina · Reviewer</option>
              <option value="viewer">Alex · Viewer</option>
              <option value="west">Jordan · Reviewer</option>
            </Select>
          </div>
        </div>
      </header>
      <main className="wrap">
        <div className="heading">
          <div>
            <div className="eyebrow">
              <i />
              {hosted ? "Browser demo" : "Local execution"} <span>/</span>{" "}
              Synthetic data
            </div>
            <h1>{page === "Overview" ? "Security overview" : page}</h1>
          </div>
          <div className="tools">
            <div className="account">
              <Cloud size={16} />
              <Select
                label="Account"
                value={other ? "west" : "main"}
                change={(v) =>
                  changeIdentity(v === "west" ? "west" : "reviewer")
                }
              >
                <option value="main">Media sandbox · 111111111111</option>
                <option value="west">Edge sandbox · 222222222222</option>
              </Select>
            </div>
            <button
              className="square"
              aria-label="Refresh"
              onClick={async () => {
                setRefreshing(true);
                await refresh();
                setTimeout(() => setRefreshing(false), 400);
              }}
            >
              <RefreshCw className={refreshing ? "spin" : ""} size={16} />
            </button>
          </div>
        </div>
        {hosted && page === "Overview" && (
          <section
            className="panel toolbar"
            style={{ marginBottom: 20, flexWrap: "wrap" }}
          >
            <div>
              <b>Try a security review</b>
              <p style={{ margin: 0 }}>
                Review the S3 plan, approve the correction and watch the audit
                history update.
              </p>
            </div>
            <div className="tools">
              <button
                className="primary"
                onClick={async () => {
                  const list = await request<{ items: Finding[] }>(
                    key,
                    "findings?resource=stream-archive",
                  );
                  if (list.items.length) setSelected(list.items[0].ID);
                }}
              >
                Open S3 finding
              </button>
              <button onClick={() => location.reload()}>Reset demo</button>
            </div>
          </section>
        )}
        {error && <p role="alert">{error}. Retrying…</p>}
        {!metrics && !error && <p>Loading account…</p>}
        {metrics && page === "Overview" && (
          <>
            <Overview m={metrics} />
            <section className="panel">
              <div className="toolbar">
                <h2>
                  Findings <small>{total}</small>
                </h2>
                <div className="tools">
                  <label className="search">
                    <Search size={16} />
                    <input
                      placeholder="Search resources"
                      aria-label="Search resources"
                      value={query}
                      onChange={(e) => {
                        setQuery(e.target.value);
                        setOffset(0);
                      }}
                    />
                  </label>
                  <Select
                    label="Severity"
                    value={severity}
                    change={(s) => {
                      setSeverity(s);
                      setOffset(0);
                    }}
                  >
                    <option value="">All severities</option>
                    {levels.map((s) => (
                      <option key={s} value={s}>
                        {name(s)}
                      </option>
                    ))}
                  </Select>
                  <Select
                    label="Status"
                    value={status}
                    change={(s) => {
                      setStatus(s);
                      setOffset(0);
                    }}
                  >
                    <option value="">All statuses</option>
                    {stages.map((s) => (
                      <option value={s} key={s}>
                        {name(s)}
                      </option>
                    ))}
                  </Select>
                </div>
              </div>
              <div className="table">
                <div className="row labels">
                  <span>Finding</span>
                  <span>Severity</span>
                  <span>Resource</span>
                  <span>Status</span>
                  <span>Detected</span>
                  <span />
                </div>
                {rows.map((f) => (
                  <button
                    key={f.ID}
                    className="row"
                    onClick={() => setSelected(f.ID)}
                  >
                    <span className="finding">
                      <Mark p={f.Policy} />
                      <span>
                        <b>{f.Policy.Title}</b>
                        <em>
                          {f.Policy.Code} · {f.Owner || "Unassigned"}
                        </em>
                      </span>
                    </span>
                    <span>
                      <Badge value={f.Policy.Severity} />
                    </span>
                    <span className="resource">
                      {resource(f.Resource)}
                      <em>{f.Region}</em>
                    </span>
                    <span>
                      <Badge value={f.Status} />
                    </span>
                    <span className="date">{time(f.Detected)}</span>
                    <ChevronRight size={16} />
                  </button>
                ))}
              </div>
              {!rows.length && (
                <p className="empty">
                  No matching findings. Check filters or seed this account.
                </p>
              )}
              <footer>
                <span>
                  {rows.length ? offset + 1 : 0}–{offset + rows.length} of{" "}
                  {total} findings
                </span>
                {total > 10 && (
                  <div className="tools">
                    <button
                      disabled={!offset}
                      onClick={() => setOffset(offset - 10)}
                    >
                      Previous
                    </button>
                    <button
                      disabled={offset + 10 >= total}
                      onClick={() => setOffset(offset + 10)}
                    >
                      Next
                    </button>
                  </div>
                )}
              </footer>
            </section>
          </>
        )}
        {metrics && page === "Event processing" && (
          <section className="panel inset">
            <h2>Delivery outcomes</h2>
            <p>
              Queue counters cover this local process. Processed events count
              durable, unique receipts in this account.
            </p>
            {Object.entries({
              "Processed events": metrics.processed,
              "Queue deliveries": metrics.queue.Deliveries,
              "Duplicate deliveries": metrics.queue.Duplicates,
              "Retry attempts": metrics.queue.Retries,
              "Dead letters": metrics.queue.DeadLetters,
              "Last failure category": metrics.queue.LastFailure || "None",
            }).map(([k, v]) => (
              <div key={k} className="metric">
                <span>{k}</span>
                <b>{v}</b>
              </div>
            ))}
          </section>
        )}
        {page === "Policies" && (
          <section className="catalog">
            {catalog.map((p) => (
              <article className="panel inset" key={p.Code}>
                <div className="tools">
                  <Mark p={p} />
                  {p.Code} · v{p.Version}
                  <Badge value={p.Severity} />
                </div>
                <h3>{p.Title}</h3>
                <p>{p.Recommendation}</p>
              </article>
            ))}
          </section>
        )}
      </main>
      <dialog
        ref={dialog}
        onCancel={close}
        onClick={(e) => {
          if (e.target === e.currentTarget) close();
        }}
      >
        {detail && (
          <div className="sheet">
            <div className="between">
              <div className="tools">
                <Mark p={detail.Policy} />
                <b>{detail.Policy.Code}</b> v{detail.Policy.Version}
              </div>
              <button className="square" aria-label="Close" onClick={close}>
                <X size={17} />
              </button>
            </div>
            <h2>{detail.Policy.Title}</h2>
            <div className="tools">
              <Badge value={detail.Policy.Severity} />
              <Badge value={detail.Status} />
            </div>
            <h3>Evidence at detection</h3>
            <p>{detail.Evidence}</p>
            <code>{detail.Resource}</code>
            <dl>
              <dt>Owner</dt>
              <dd>{detail.Owner || "Unassigned"}</dd>
              <dt>Signal</dt>
              <dd>{detail.Signal.Operation}</dd>
              <dt>Actor</dt>
              <dd>{detail.Signal.Actor}</dd>
              <dt>Current check</dt>
              <dd>{checks[detail.Policy.Code]}</dd>
            </dl>
            <div className="plan">
              <h3>
                <LockKeyhole size={16} />
                Remediation plan
              </h3>
              <p>{detail.Policy.Recommendation}</p>
              {detail.Plan && (
                <>
                  <code>{detail.Plan.Digest}</code>
                  {detail.Status === "UNDER_REVIEW" && (
                    <p>Review by {time(detail.Plan.Expires)}</p>
                  )}
                </>
              )}
              {key === "viewer" ? (
                <p>Read-only identity. A reviewer must authorize changes.</p>
              ) : (
                <div className="tools">
                  {detail.Status === "OPEN" && (
                    <button
                      className="primary"
                      disabled={busy}
                      onClick={() => action("review")}
                    >
                      Review plan <ArrowRight size={15} />
                    </button>
                  )}
                  {detail.Status === "UNDER_REVIEW" && (
                    <>
                      <button
                        className="primary"
                        disabled={busy}
                        onClick={() => action("approve")}
                      >
                        Approve correction
                      </button>
                      <button disabled={busy} onClick={() => action("reject")}>
                        Reject
                      </button>
                    </>
                  )}
                  {["FAILED", "REJECTED", "EXPIRED"].includes(
                    detail.Status,
                  ) && (
                    <button disabled={busy} onClick={() => action("reopen")}>
                      Reopen finding
                    </button>
                  )}
                </div>
              )}
              {detail.Status === "RESOLVED" && (
                <h3>
                  <CheckCircle2 size={17} />
                  Correction verified
                </h3>
              )}
              {actionError && <p role="alert">{actionError}</p>}
            </div>
            <h3>
              <CalendarClock size={16} />
              Workflow &amp; audit history
            </h3>
            <ol>
              {history
                .slice()
                .reverse()
                .map((h) => (
                  <li key={h.ID}>
                    <b>{h.Message}</b>
                    <em>
                      {name(h.To)} · {h.Actor} · {time(h.At)}
                    </em>
                  </li>
                ))}
            </ol>
          </div>
        )}
      </dialog>
    </>
  );
}
const root = document.getElementById("root")!;
if (hosted)
  root.innerHTML =
    '<main class="wrap"><h1>CloudGuard</h1><p>Loading the Go security engine in your browser…</p></main>';
start()
  .then(() => createRoot(root).render(<App />))
  .catch(() => {
    root.textContent =
      "CloudGuard could not load. Refresh to retry with WebAssembly enabled.";
  });
