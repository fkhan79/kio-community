import { useEffect, useState, type ReactNode } from "react";
import { NavLink } from "react-router-dom";
import {
  Box,
  Database,
  FileSearch,
  KeyRound,
  LayoutDashboard,
  Lock,
  Moon,
  ShieldCheck,
  Sun,
  Webhook,
} from "lucide-react";
import { useLicense } from "../context/LicenseContext";

const primaryNav = [
  { to: "/", label: "Overview", icon: LayoutDashboard, end: true },
  { to: "/buckets", label: "Buckets", icon: Database, end: false },
  { to: "/license", label: "License", icon: KeyRound, end: false },
];

const enterpriseNav = [
  { to: "/enterprise/audit-logs", label: "Audit Logs", icon: FileSearch, feature: "audit_logs" },
  { to: "/enterprise/sso", label: "SSO / OIDC", icon: ShieldCheck, feature: "sso" },
  { to: "/enterprise/object-lock", label: "Object Lock", icon: Lock, feature: "object_lock" },
  { to: "/enterprise/webhooks", label: "Webhooks", icon: Webhook, feature: "webhooks" },
];

export function Layout({ children }: { children: ReactNode }) {
  const { tier, hasFeature } = useLicense();
  const [dark, setDark] = useState<boolean>(() => {
    try {
      const saved = window.localStorage.getItem("kio-theme");
      if (saved === "light") return false;
      if (saved === "dark") return true;
    } catch {
      // ignore storage errors
    }
    return true;
  });

  useEffect(() => {
    const root = document.documentElement;
    if (dark) {
      root.classList.add("dark");
    } else {
      root.classList.remove("dark");
    }
    try {
      window.localStorage.setItem("kio-theme", dark ? "dark" : "light");
    } catch {
      // ignore storage errors
    }
  }, [dark]);

  const tierUpper = tier === "enterprise" ? "ENTERPRISE" : "COMMUNITY";

  return (
    <div className="flex min-h-screen bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      <aside className="flex w-64 shrink-0 flex-col border-r border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-900/70">
        <div className="flex items-center gap-3 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
          <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-indigo-600/10 text-indigo-600 ring-1 ring-indigo-500/30 dark:bg-indigo-500/20 dark:text-indigo-300">
            <Box className="h-5 w-5" aria-hidden="true" />
          </div>
          <div>
            <div className="text-base font-bold tracking-tight text-slate-900 dark:text-white">
              KIO
            </div>
            <div className="text-xs text-slate-500 dark:text-slate-400">
              Kinetic I/O · AtlasCore Soft
            </div>
          </div>
        </div>

        <nav className="flex-1 space-y-6 px-3 py-4">
          <div className="space-y-1">
            <div className="px-3 pb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
              Storage
            </div>
            {primaryNav.map((item) => {
              const Icon = item.icon;
              return (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  className={({ isActive }) =>
                    `flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm font-medium transition ${
                      isActive
                        ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300"
                        : "text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/70 dark:hover:text-slate-100"
                    }`
                  }
                >
                  <Icon className="h-4 w-4" aria-hidden="true" />
                  <span>{item.label}</span>
                </NavLink>
              );
            })}
          </div>

          <div className="space-y-1">
            <div className="px-3 pb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
              Enterprise
            </div>
            {enterpriseNav.map((item) => {
              const Icon = item.icon;
              const unlocked = hasFeature(item.feature);
              return (
                <NavLink
                  key={item.to}
                  to={item.to}
                  className={({ isActive }) =>
                    `flex items-center justify-between rounded-lg px-3 py-2 text-sm font-medium transition ${
                      isActive
                        ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300"
                        : "text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/70 dark:hover:text-slate-100"
                    }`
                  }
                >
                  <span className="flex items-center gap-2.5">
                    <Icon className="h-4 w-4" aria-hidden="true" />
                    <span>{item.label}</span>
                  </span>
                  {!unlocked && (
                    <Lock className="h-3.5 w-3.5 text-slate-400 dark:text-slate-500" aria-hidden="true" />
                  )}
                </NavLink>
              );
            })}
          </div>
        </nav>

        <div className="border-t border-slate-200 px-4 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">
          Keep It Offline · Zero-Telemetry
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-16 items-center justify-between border-b border-slate-200 bg-white px-6 dark:border-slate-800 dark:bg-slate-900/50">
          <div className="text-sm font-medium text-slate-600 dark:text-slate-300">
            Object Storage Console
          </div>
          <div className="flex items-center gap-3">
            <span
              data-testid="topbar-tier-badge"
              className={`inline-flex items-center rounded-full px-3 py-1 text-xs font-semibold tracking-wider ring-1 ${
                tierUpper === "ENTERPRISE"
                  ? "bg-emerald-500/10 text-emerald-700 ring-emerald-500/30 dark:text-emerald-300"
                  : "bg-indigo-500/10 text-indigo-700 ring-indigo-500/30 dark:text-indigo-300"
              }`}
            >
              {tierUpper}
            </span>
            <button
              type="button"
              onClick={() => setDark((d) => !d)}
              aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
              className="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-slate-200 bg-slate-50 text-slate-600 transition hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700"
            >
              {dark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </button>
          </div>
        </header>

        <main className="flex-1 overflow-y-auto p-6">{children}</main>
      </div>
    </div>
  );
}
