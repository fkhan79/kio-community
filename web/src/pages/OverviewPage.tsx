import { useCallback, useEffect, useState } from "react";
import { Activity, Database, FileBox, HardDrive, RefreshCw, Shield } from "lucide-react";
import { fetchReady, fetchStatus, type StatusResponse } from "../api/client";
import { useLicense } from "../context/LicenseContext";

export function OverviewPage() {
  const { tier } = useLicense();
  const [status, setStatus] = useState<StatusResponse | null>(null);
  const [ready, setReady] = useState<"loading" | "ok" | "error">("loading");
  const [error, setError] = useState<string | null>(null);
  const [lastChecked, setLastChecked] = useState<string | null>(null);

  const load = useCallback(async () => {
    const [statusRes, readyOk] = await Promise.allSettled([fetchStatus(), fetchReady()]);

    if (statusRes.status === "fulfilled") {
      setStatus(statusRes.value);
      setError(null);
    } else {
      setError("Unable to reach KIO Control API.");
    }

    setReady(readyOk.status === "fulfilled" && readyOk.value ? "ok" : "error");
    setLastChecked(new Date().toLocaleTimeString());
  }, []);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => {
      void load();
    }, 10000);
    return () => window.clearInterval(timer);
  }, [load]);

  const effectiveTier = (status?.edition || tier || "community").toUpperCase();

  return (
    <div className="mx-auto max-w-6xl space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900 dark:text-white">
            Overview
          </h1>
          <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">
            Kinetic I/O (Keep It Offline) — single-binary S3-compatible object storage by AtlasCore Soft.
          </p>
        </div>

        <div className="flex items-center gap-3">
          <span
            data-testid="overview-tier-badge"
            className={`inline-flex items-center rounded-full px-3 py-1 text-xs font-semibold tracking-wider ring-1 ${
              effectiveTier === "ENTERPRISE"
                ? "bg-emerald-500/10 text-emerald-700 ring-emerald-500/30 dark:text-emerald-300"
                : "bg-indigo-500/10 text-indigo-700 ring-indigo-500/30 dark:text-indigo-300"
            }`}
          >
            {effectiveTier}
          </span>
          <span
            data-testid="health-indicator"
            className={`inline-flex items-center gap-2 rounded-full px-3 py-1 text-xs font-medium ring-1 ${
              ready === "loading"
                ? "bg-slate-200/70 text-slate-600 ring-slate-300 dark:bg-slate-800 dark:text-slate-300 dark:ring-slate-700"
                : ready === "ok"
                  ? "bg-emerald-500/10 text-emerald-700 ring-emerald-500/30 dark:text-emerald-300"
                  : "bg-rose-500/10 text-rose-700 ring-rose-500/30 dark:text-rose-300"
            }`}
          >
            <span
              className={`h-2 w-2 rounded-full ${
                ready === "loading"
                  ? "bg-slate-400"
                  : ready === "ok"
                    ? "bg-emerald-500"
                    : "bg-rose-500"
              }`}
            />
            {ready === "loading" ? "Checking..." : ready === "ok" ? "Healthy" : "Degraded"}
          </span>
          <button
            type="button"
            onClick={() => void load()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
          >
            <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
            Refresh
          </button>
        </div>
      </div>

      {error && (
        <div
          role="alert"
          className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-sm text-rose-700 dark:text-rose-200"
        >
          {error}
        </div>
      )}

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <StatCard
          label="Buckets"
          value={status ? String(status.buckets_count) : "—"}
          icon={Database}
        />
        <StatCard
          label="Objects"
          value={status && status.objects_count !== undefined ? String(status.objects_count) : "—"}
          icon={FileBox}
        />
        <StatCard label="S3 Endpoint" value={status?.api_addr ?? ":9000"} icon={Activity} mono />
        <StatCard
          label="Mode"
          value={status?.airgap === false ? "Standard" : "Air-Gapped"}
          icon={Shield}
        />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <section className="rounded-xl border border-slate-200 bg-white p-6 shadow-sm dark:border-slate-800 dark:bg-slate-900/60">
          <div className="flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-white">
            <HardDrive className="h-4 w-4 text-indigo-500" aria-hidden="true" />
            Storage Location
          </div>
          <p className="mt-3 break-all rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 font-mono text-sm text-slate-800 dark:border-slate-800 dark:bg-slate-950/70 dark:text-slate-200">
            {status?.storage_path ?? "—"}
          </p>
          <p className="mt-2 text-xs text-slate-500 dark:text-slate-400">
            Atomic disk writes powered by the Rust kio-engine static library.
          </p>
        </section>

        <section className="rounded-xl border border-slate-200 bg-white p-6 shadow-sm dark:border-slate-800 dark:bg-slate-900/60">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-white">
              <Activity className="h-4 w-4 text-emerald-500" aria-hidden="true" />
              Readiness Probe
            </div>
            {lastChecked && (
              <span className="text-xs text-slate-500 dark:text-slate-400">
                Checked {lastChecked}
              </span>
            )}
          </div>
          <p className="mt-3 text-sm text-slate-600 dark:text-slate-300">
            Endpoint: <span className="font-mono text-xs">/kio/health/ready</span>
          </p>
          <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
            Polled every 10 seconds to verify storage directory writability and metadata DB access.
          </p>
        </section>
      </div>
    </div>
  );
}

function StatCard({
  label,
  value,
  icon: Icon,
  mono = false,
}: {
  label: string;
  value: string;
  icon: typeof Database;
  mono?: boolean;
}) {
  return (
    <div className="rounded-xl border border-slate-200 bg-white p-5 shadow-sm dark:border-slate-800 dark:bg-slate-900/60">
      <div className="flex items-center justify-between">
        <span className="text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
          {label}
        </span>
        <Icon className="h-4 w-4 text-slate-400" aria-hidden="true" />
      </div>
      <div
        className={`mt-2 text-2xl font-semibold text-slate-900 dark:text-white ${
          mono ? "font-mono text-lg" : ""
        }`}
      >
        {value}
      </div>
    </div>
  );
}
