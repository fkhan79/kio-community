export interface StatusResponse {
  product: string;
  vendor: string;
  edition: string;
  version: string;
  airgap: boolean;
  storage_path: string;
  api_addr: string;
  console_addr: string;
  buckets_count: number;
  objects_count?: number;
}

export interface LicenseClaims {
  license_id?: string;
  customer?: string;
  product?: string;
  tier: string;
  features: string[];
  issued_at?: string;
  expires_at: string;
}

export interface LicenseStatusResponse {
  tier: string;
  edition: string;
  active: boolean;
  features: string[];
  claims: LicenseClaims | null;
}

export interface BucketSummary {
  name: string;
  creation_date: string;
  object_count: number;
}

export interface ObjectItem {
  key: string;
  size: number;
  last_modified: string;
  etag: string;
  content_type?: string;
}

export interface ListObjectsResponse {
  objects: ObjectItem[];
  common_prefixes: string[];
  is_truncated: boolean;
}

async function readErrorMessage(res: Response, fallback: string): Promise<string> {
  try {
    const data = (await res.json()) as { message?: string; error?: string };
    return data.message || data.error || fallback;
  } catch {
    return fallback;
  }
}

export async function fetchStatus(): Promise<StatusResponse> {
  const res = await fetch("/kio/api/v1/status", { cache: "no-store" });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, "Unable to reach KIO Control API."));
  }
  return (await res.json()) as StatusResponse;
}

export async function fetchReady(): Promise<boolean> {
  try {
    const res = await fetch("/kio/health/ready", { cache: "no-store" });
    return res.ok;
  } catch {
    return false;
  }
}

export async function fetchLive(): Promise<boolean> {
  try {
    const res = await fetch("/kio/health/live", { cache: "no-store" });
    return res.ok;
  } catch {
    return false;
  }
}

export async function fetchLicenseStatus(): Promise<LicenseStatusResponse> {
  const res = await fetch("/api/v1/license", { cache: "no-store" });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, "Failed to load license status."));
  }
  return (await res.json()) as LicenseStatusResponse;
}

export async function activateLicense(rawContent: string): Promise<LicenseStatusResponse> {
  const res = await fetch("/api/v1/license/activate", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ license: rawContent.trim() }),
  });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, "Invalid or expired license file."));
  }
  return (await res.json()) as LicenseStatusResponse;
}

export async function fetchBuckets(): Promise<BucketSummary[]> {
  const res = await fetch("/api/v1/buckets", { cache: "no-store" });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, "Failed to list buckets."));
  }
  const data = (await res.json()) as { buckets?: BucketSummary[] };
  return data.buckets ?? [];
}

export async function createBucket(name: string): Promise<void> {
  const res = await fetch("/api/v1/buckets", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name }),
  });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, "Failed to create bucket."));
  }
}

export async function deleteBucket(name: string): Promise<void> {
  const res = await fetch(`/api/v1/buckets/${encodeURIComponent(name)}`, {
    method: "DELETE",
  });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, "Failed to delete bucket."));
  }
}

export async function fetchObjects(bucket: string, prefix = ""): Promise<ListObjectsResponse> {
  const params = new URLSearchParams();
  if (prefix) params.set("prefix", prefix);
  const qs = params.toString();
  const res = await fetch(
    `/api/v1/buckets/${encodeURIComponent(bucket)}/objects${qs ? `?${qs}` : ""}`,
    { cache: "no-store" }
  );
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, "Failed to list objects."));
  }
  return (await res.json()) as ListObjectsResponse;
}

function encodeObjectKey(key: string): string {
  return key
    .split("/")
    .map((segment) => encodeURIComponent(segment))
    .join("/");
}

export async function uploadObject(bucket: string, key: string, file: File): Promise<ObjectItem> {
  const res = await fetch(
    `/api/v1/buckets/${encodeURIComponent(bucket)}/objects/${encodeObjectKey(key)}`,
    {
      method: "PUT",
      headers: {
        "Content-Type": file.type || "application/octet-stream",
      },
      body: file,
    }
  );
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, `Failed to upload ${key}.`));
  }
  return (await res.json()) as ObjectItem;
}

export function objectDownloadUrl(bucket: string, key: string): string {
  return `/api/v1/buckets/${encodeURIComponent(bucket)}/objects/${encodeObjectKey(key)}`;
}

export async function deleteObject(bucket: string, key: string): Promise<void> {
  const res = await fetch(
    `/api/v1/buckets/${encodeURIComponent(bucket)}/objects/${encodeObjectKey(key)}`,
    { method: "DELETE" }
  );
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, `Failed to delete ${key}.`));
  }
}

export function formatBytes(bytes: number): string {
  if (bytes === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const value = bytes / Math.pow(1024, idx);
  return `${value >= 10 || idx === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[idx]}`;
}
