import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { ArrowRight, Lock, Sparkles } from "lucide-react";
import { useLicense } from "../context/LicenseContext";

interface FeatureGateProps {
  feature: string;
  title?: string;
  description?: string;
  children: ReactNode;
}

export function FeatureGate({ feature, title, description, children }: FeatureGateProps) {
  const { hasFeature, tier } = useLicense();

  if (hasFeature(feature)) {
    return <>{children}</>;
  }

  return (
    <div
      data-testid="feature-gate-locked"
      className="mx-auto max-w-2xl rounded-2xl border border-slate-200 bg-white p-8 text-center shadow-sm dark:border-slate-800 dark:bg-slate-900/70"
    >
      <div className="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-xl bg-amber-500/10 text-amber-600 ring-1 ring-amber-500/30 dark:text-amber-400">
        <Lock className="h-6 w-6" aria-hidden="true" />
      </div>
      <span className="inline-flex items-center gap-1.5 rounded-full bg-indigo-500/10 px-3 py-1 text-xs font-semibold uppercase tracking-wide text-indigo-600 ring-1 ring-indigo-500/20 dark:text-indigo-300">
        <Sparkles className="h-3.5 w-3.5" aria-hidden="true" />
        Enterprise Feature · {feature}
      </span>
      <h2 className="mt-4 text-xl font-semibold text-slate-900 dark:text-white">
        {title ?? "Upgrade to KIO Enterprise by AtlasCore Soft"}
      </h2>
      <p className="mx-auto mt-2 max-w-md text-sm text-slate-600 dark:text-slate-400">
        {description ??
          `This module requires an active KIO Enterprise license granting "${feature}". Your current tier is ${tier.toUpperCase()}.`}
      </p>
      <div className="mt-6 flex items-center justify-center gap-3">
        <Link
          to="/license"
          className="inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white shadow-sm transition hover:bg-indigo-500"
        >
          Activate Enterprise License
          <ArrowRight className="h-4 w-4" aria-hidden="true" />
        </Link>
      </div>
    </div>
  );
}
