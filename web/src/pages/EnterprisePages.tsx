import { FileSearch, Lock, ShieldCheck, Webhook } from "lucide-react";
import { FeatureGate } from "../components/FeatureGate";

export function AuditLogsPage() {
  return (
    <FeatureGate
      feature="audit_logs"
      title="Audit Logs"
      description="Tamper-evident S3 and Console access logs with compliance exports require KIO Enterprise."
    >
      <EnterpriseReadyCard
        icon={FileSearch}
        title="Audit Logs"
        description="Audit logging is enabled for your Enterprise license."
      />
    </FeatureGate>
  );
}

export function SSOPage() {
  return (
    <FeatureGate
      feature="sso"
      title="SSO / OIDC"
      description="Single Sign-On via OIDC and SAML identity providers requires KIO Enterprise."
    >
      <EnterpriseReadyCard
        icon={ShieldCheck}
        title="SSO / OIDC"
        description="Enterprise identity federation is unlocked."
      />
    </FeatureGate>
  );
}

export function ObjectLockPage() {
  return (
    <FeatureGate
      feature="object_lock"
      title="Object Lock (WORM)"
      description="Immutable retention policies and legal holds require KIO Enterprise."
    >
      <EnterpriseReadyCard
        icon={Lock}
        title="Object Lock"
        description="WORM retention controls are unlocked."
      />
    </FeatureGate>
  );
}

export function WebhooksPage() {
  return (
    <FeatureGate
      feature="webhooks"
      title="Event Webhooks"
      description="Real-time bucket event notifications to external endpoints require KIO Enterprise."
    >
      <EnterpriseReadyCard
        icon={Webhook}
        title="Webhooks"
        description="Webhook event delivery is unlocked."
      />
    </FeatureGate>
  );
}

function EnterpriseReadyCard({
  icon: Icon,
  title,
  description,
}: {
  icon: typeof Lock;
  title: string;
  description: string;
}) {
  return (
    <div className="mx-auto max-w-4xl rounded-xl border border-emerald-500/30 bg-white p-6 shadow-sm dark:bg-slate-900/60">
      <div className="flex items-center gap-3">
        <div className="flex h-10 w-10 items-center justify-center rounded-lg bg-emerald-500/10 text-emerald-600 dark:text-emerald-300">
          <Icon className="h-5 w-5" aria-hidden="true" />
        </div>
        <div>
          <h1 className="text-xl font-semibold text-slate-900 dark:text-white">{title}</h1>
          <p className="text-sm text-slate-500 dark:text-slate-400">{description}</p>
        </div>
      </div>
    </div>
  );
}
