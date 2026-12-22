import { useRef, useState, type DragEvent, type FormEvent } from "react";
import { CheckCircle2, KeyRound, ShieldAlert, UploadCloud } from "lucide-react";
import { activateLicense } from "../api/client";
import { useLicense } from "../context/LicenseContext";

export function LicensePage() {
  const { license, tier, setLicense } = useLicense();
  const [rawLicense, setRawLicense] = useState("");
  const [dragging, setDragging] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const submitContent = async (content: string) => {
    const trimmed = content.trim();
    if (!trimmed) {
      setError("Please drop a .lic file or paste your signed license JSON.");
      return;
    }
    setSubmitting(true);
    setError(null);
    setSuccess(null);
    try {
      const updated = await activateLicense(trimmed);
      setLicense(updated);
      setRawLicense("");
      setSuccess(`License activated successfully (${updated.tier.toUpperCase()}).`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to activate license.");
    } finally {
      setSubmitting(false);
    }
  };

  const handleFile = async (file: File | undefined) => {
    if (!file) return;
    try {
      const text = await file.text();
      setRawLicense(text);
      await submitContent(text);
    } catch {
      setError("Unable to read the selected license file.");
    }
  };

  const handleDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    setDragging(false);
    void handleFile(e.dataTransfer.files?.[0]);
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    void submitContent(rawLicense);
  };

  const tierUpper = tier === "enterprise" ? "ENTERPRISE" : "COMMUNITY";

  return (
    <div className="mx-auto max-w-4xl space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900 dark:text-white">
          License & Edition
        </h1>
        <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">
          Offline Ed25519 verification — zero outbound network calls required.
        </p>
      </div>

      <section className="rounded-xl border border-slate-200 bg-white p-6 shadow-sm dark:border-slate-800 dark:bg-slate-900/60">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-lg bg-indigo-500/10 text-indigo-600 ring-1 ring-indigo-500/20 dark:text-indigo-300">
              <KeyRound className="h-5 w-5" aria-hidden="true" />
            </div>
            <div>
              <h2 className="text-base font-semibold text-slate-900 dark:text-white">
                Current License
              </h2>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                {license.active
                  ? "Verified offline signature"
                  : "Running on KIO Community edition"}
              </p>
            </div>
          </div>

          <span
            data-testid="license-tier-badge"
            className={`inline-flex items-center rounded-full px-3 py-1 text-xs font-semibold tracking-wider ring-1 ${
              tierUpper === "ENTERPRISE"
                ? "bg-emerald-500/10 text-emerald-700 ring-emerald-500/30 dark:text-emerald-300"
                : "bg-indigo-500/10 text-indigo-700 ring-indigo-500/30 dark:text-indigo-300"
            }`}
          >
            {tierUpper}
          </span>
        </div>

        <dl className="mt-5 grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div className="rounded-lg border border-slate-200 bg-slate-50 p-3 dark:border-slate-800 dark:bg-slate-950/60">
            <dt className="text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
              Organization
            </dt>
            <dd className="mt-1 text-sm font-medium text-slate-900 dark:text-white">
              {license.claims?.customer || "—"}
            </dd>
          </div>
          <div className="rounded-lg border border-slate-200 bg-slate-50 p-3 dark:border-slate-800 dark:bg-slate-950/60">
            <dt className="text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
              License ID
            </dt>
            <dd className="mt-1 font-mono text-sm text-slate-900 dark:text-white">
              {license.claims?.license_id || "—"}
            </dd>
          </div>
          <div className="rounded-lg border border-slate-200 bg-slate-50 p-3 dark:border-slate-800 dark:bg-slate-950/60">
            <dt className="text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
              Expires
            </dt>
            <dd className="mt-1 text-sm font-medium text-slate-900 dark:text-white">
              {license.claims?.expires_at
                ? new Date(license.claims.expires_at).toLocaleDateString()
                : "Never (Community)"}
            </dd>
          </div>
        </dl>

        {license.features.length > 0 && (
          <div className="mt-4">
            <div className="text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
              Enabled Features
            </div>
            <div className="mt-2 flex flex-wrap gap-2">
              {license.features.map((f) => (
                <span
                  key={f}
                  className="rounded-full bg-emerald-500/10 px-2.5 py-0.5 font-mono text-xs text-emerald-700 ring-1 ring-emerald-500/30 dark:text-emerald-300"
                >
                  {f}
                </span>
              ))}
            </div>
          </div>
        )}
      </section>

      <section className="rounded-xl border border-slate-200 bg-white p-6 shadow-sm dark:border-slate-800 dark:bg-slate-900/60">
        <h2 className="text-base font-semibold text-slate-900 dark:text-white">
          Activate Offline License (.lic)
        </h2>

        <div
          onDragOver={(e) => {
            e.preventDefault();
            setDragging(true);
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={handleDrop}
          className={`mt-4 flex flex-col items-center justify-center rounded-xl border-2 border-dashed p-6 text-center transition ${
            dragging
              ? "border-indigo-500 bg-indigo-50 dark:bg-indigo-500/10"
              : "border-slate-300 bg-slate-50 dark:border-slate-700 dark:bg-slate-950/40"
          }`}
        >
          <UploadCloud className="h-7 w-7 text-indigo-500" aria-hidden="true" />
          <p className="mt-2 text-sm font-medium text-slate-800 dark:text-slate-200">
            Drop your <span className="font-mono">.lic</span> file here
          </p>
          <input
            ref={fileInputRef}
            type="file"
            accept=".lic,.json,application/json"
            onChange={(e) => void handleFile(e.target.files?.[0])}
            className="sr-only"
            aria-label="Select license file"
          />
          <button
            type="button"
            onClick={() => fileInputRef.current?.click()}
            className="mt-3 rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
          >
            Select .lic File
          </button>
        </div>

        <form onSubmit={handleSubmit} className="mt-4 space-y-3">
          <label
            htmlFor="license-json"
            className="block text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400"
          >
            Or Paste Signed License JSON
          </label>
          <textarea
            id="license-json"
            rows={4}
            value={rawLicense}
            onChange={(e) => setRawLicense(e.target.value)}
            placeholder='{"version":1,"payload":"...","signature":"..."}'
            className="w-full rounded-lg border border-slate-300 bg-white p-3 font-mono text-xs text-slate-900 outline-none focus:border-indigo-500 focus:ring-2 focus:ring-indigo-500/20 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
          />

          {error && (
            <div
              role="alert"
              className="flex items-start gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-sm text-rose-700 dark:text-rose-200"
            >
              <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
              <span>{error}</span>
            </div>
          )}

          {success && (
            <div className="flex items-start gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-sm text-emerald-700 dark:text-emerald-200">
              <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
              <span>{success}</span>
            </div>
          )}

          <div className="flex justify-end">
            <button
              type="submit"
              disabled={submitting}
              className="rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white shadow-sm transition hover:bg-indigo-500 disabled:opacity-60"
            >
              {submitting ? "Activating..." : "Activate License"}
            </button>
          </div>
        </form>
      </section>
    </div>
  );
}
