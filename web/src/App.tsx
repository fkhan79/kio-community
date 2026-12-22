import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { Layout } from "./components/Layout";
import { LicenseProvider } from "./context/LicenseContext";
import { OverviewPage } from "./pages/OverviewPage";
import { BucketsPage } from "./pages/BucketsPage";
import { BucketBrowserPage } from "./pages/BucketBrowserPage";
import { LicensePage } from "./pages/LicensePage";
import {
  AuditLogsPage,
  ObjectLockPage,
  SSOPage,
  WebhooksPage,
} from "./pages/EnterprisePages";

export function AppRoutes() {
  return (
    <Layout>
      <Routes>
        <Route path="/" element={<OverviewPage />} />
        <Route path="/buckets" element={<BucketsPage />} />
        <Route path="/buckets/:name" element={<BucketBrowserPage />} />
        <Route path="/license" element={<LicensePage />} />
        <Route path="/console/license" element={<Navigate to="/license" replace />} />
        <Route path="/enterprise/audit-logs" element={<AuditLogsPage />} />
        <Route path="/enterprise/sso" element={<SSOPage />} />
        <Route path="/enterprise/object-lock" element={<ObjectLockPage />} />
        <Route path="/enterprise/webhooks" element={<WebhooksPage />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Layout>
  );
}

export default function App() {
  return (
    <BrowserRouter>
      <LicenseProvider>
        <AppRoutes />
      </LicenseProvider>
    </BrowserRouter>
  );
}
