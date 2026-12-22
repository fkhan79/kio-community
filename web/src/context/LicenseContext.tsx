import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { fetchLicenseStatus, type LicenseStatusResponse } from "../api/client";

const defaultCommunityLicense: LicenseStatusResponse = {
  tier: "community",
  edition: "community",
  active: false,
  features: [],
  claims: null,
};

interface LicenseContextValue {
  license: LicenseStatusResponse;
  tier: string;
  loading: boolean;
  hasFeature: (feature: string) => boolean;
  refreshLicense: () => Promise<void>;
  setLicense: (next: LicenseStatusResponse) => void;
}

const LicenseContext = createContext<LicenseContextValue>({
  license: defaultCommunityLicense,
  tier: "community",
  loading: false,
  hasFeature: () => false,
  refreshLicense: async () => {},
  setLicense: () => {},
});

export function LicenseProvider({
  children,
  initialLicense,
  skipInitialFetch = false,
}: {
  children: ReactNode;
  initialLicense?: LicenseStatusResponse;
  skipInitialFetch?: boolean;
}) {
  const [license, setLicenseState] = useState<LicenseStatusResponse>(
    initialLicense ?? defaultCommunityLicense
  );
  const [loading, setLoading] = useState<boolean>(!skipInitialFetch && !initialLicense);

  const refreshLicense = useCallback(async () => {
    try {
      const data = await fetchLicenseStatus();
      setLicenseState(data);
    } catch {
      setLicenseState((prev) => prev);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!skipInitialFetch) {
      void refreshLicense();
    }
  }, [refreshLicense, skipInitialFetch]);

  const hasFeature = useCallback(
    (feature: string) => {
      const norm = feature.trim().toLowerCase();
      if (!norm) return false;
      return license.features.some((f) => f.trim().toLowerCase() === norm);
    },
    [license.features]
  );

  const tier = (license.tier || "community").toLowerCase();

  return (
    <LicenseContext.Provider
      value={{
        license,
        tier,
        loading,
        hasFeature,
        refreshLicense,
        setLicense: setLicenseState,
      }}
    >
      {children}
    </LicenseContext.Provider>
  );
}

export function useLicense() {
  return useContext(LicenseContext);
}
