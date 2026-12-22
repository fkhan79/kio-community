import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { FeatureGate } from "../components/FeatureGate";
import { LicenseProvider } from "../context/LicenseContext";
import { OverviewPage } from "../pages/OverviewPage";
import { LicensePage } from "../pages/LicensePage";

describe("KIO Embedded Dashboard", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("FeatureGate renders locked paywall UI on community and children when unlocked", () => {
    const { rerender } = render(
      <MemoryRouter>
        <LicenseProvider
          skipInitialFetch
          initialLicense={{
            tier: "community",
            edition: "community",
            active: false,
            features: [],
            claims: null,
          }}
        >
          <FeatureGate feature="audit_logs" title="Audit Logs">
            <div>Unlocked Audit Console</div>
          </FeatureGate>
        </LicenseProvider>
      </MemoryRouter>
    );

    expect(screen.getByTestId("feature-gate-locked")).toBeInTheDocument();
    expect(screen.queryByText("Unlocked Audit Console")).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Activate Enterprise License/i })).toHaveAttribute(
      "href",
      "/license"
    );

    rerender(
      <MemoryRouter>
        <LicenseProvider
          key="ent"
          skipInitialFetch
          initialLicense={{
            tier: "enterprise",
            edition: "enterprise",
            active: true,
            features: ["audit_logs"],
            claims: {
              license_id: "lic-1",
              customer: "AtlasCore Customer",
              tier: "enterprise",
              features: ["audit_logs"],
              expires_at: "2030-01-01T00:00:00Z",
            },
          }}
        >
          <FeatureGate feature="audit_logs" title="Audit Logs">
            <div>Unlocked Audit Console</div>
          </FeatureGate>
        </LicenseProvider>
      </MemoryRouter>
    );

    expect(screen.getByText("Unlocked Audit Console")).toBeInTheDocument();
    expect(screen.queryByTestId("feature-gate-locked")).not.toBeInTheDocument();
  });

  it("Overview renders health status, counts, storage path, and tier badge from mocked APIs", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url === "/kio/api/v1/status") {
          return new Response(
            JSON.stringify({
              product: "KIO",
              vendor: "AtlasCore Soft",
              edition: "enterprise",
              version: "0.1.0",
              airgap: true,
              storage_path: "/var/lib/kio/data",
              api_addr: ":9000",
              console_addr: ":9001",
              buckets_count: 3,
              objects_count: 42,
            }),
            { status: 200, headers: { "Content-Type": "application/json" } }
          );
        }
        if (url === "/kio/health/ready") {
          return new Response(JSON.stringify({ status: "ok" }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          });
        }
        return new Response("not found", { status: 404 });
      })
    );

    render(
      <MemoryRouter>
        <LicenseProvider
          skipInitialFetch
          initialLicense={{
            tier: "enterprise",
            edition: "enterprise",
            active: true,
            features: ["audit_logs"],
            claims: null,
          }}
        >
          <OverviewPage />
        </LicenseProvider>
      </MemoryRouter>
    );

    await waitFor(() => {
      expect(screen.getByText("/var/lib/kio/data")).toBeInTheDocument();
    });
    expect(screen.getByTestId("health-indicator")).toHaveTextContent("Healthy");
    expect(screen.getByTestId("overview-tier-badge")).toHaveTextContent("ENTERPRISE");
    expect(screen.getByText("3")).toBeInTheDocument();
    expect(screen.getByText("42")).toBeInTheDocument();
  });

  it("LicensePage handles invalid .lic activation error cleanly", async () => {
    const user = userEvent.setup();
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        if (String(input) === "/api/v1/license/activate") {
          return new Response(
            JSON.stringify({
              error: "invalid_license",
              message: "license: invalid Ed25519 signature",
            }),
            { status: 400, headers: { "Content-Type": "application/json" } }
          );
        }
        return new Response("not found", { status: 404 });
      })
    );

    render(
      <MemoryRouter>
        <LicenseProvider
          skipInitialFetch
          initialLicense={{
            tier: "community",
            edition: "community",
            active: false,
            features: [],
            claims: null,
          }}
        >
          <LicensePage />
        </LicenseProvider>
      </MemoryRouter>
    );

    const textarea = screen.getByLabelText(/Or Paste Signed License JSON/i);
    fireEvent.change(textarea, {
      target: { value: '{"version":1,"payload":"bad","signature":"bad"}' },
    });
    await user.click(screen.getByRole("button", { name: "Activate License" }));

    await waitFor(() => {
      expect(screen.getByRole("alert")).toHaveTextContent("invalid Ed25519 signature");
    });
    expect(screen.getByTestId("license-tier-badge")).toHaveTextContent("COMMUNITY");
  });
});
