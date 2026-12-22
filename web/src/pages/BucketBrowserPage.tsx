import { useCallback, useEffect, useRef, useState, type DragEvent } from "react";
import { Link, useParams } from "react-router-dom";
import {
  ArrowLeft,
  Download,
  FileText,
  Search,
  Trash2,
  UploadCloud,
} from "lucide-react";
import {
  deleteObject,
  fetchObjects,
  formatBytes,
  objectDownloadUrl,
  uploadObject,
  type ObjectItem,
} from "../api/client";

export function BucketBrowserPage() {
  const { name = "" } = useParams<{ name: string }>();
  const bucketName = decodeURIComponent(name);
  const [objects, setObjects] = useState<ObjectItem[]>([]);
  const [prefix, setPrefix] = useState("");
  const [loading, setLoading] = useState(true);
  const [uploading, setUploading] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const data = await fetchObjects(bucketName, prefix);
      setObjects(data.objects);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load objects.");
    } finally {
      setLoading(false);
    }
  }, [bucketName, prefix]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleFiles = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0) return;
    setUploading(true);
    setError(null);
    setNotice(null);
    try {
      for (const file of Array.from(fileList)) {
        const key = prefix ? `${prefix.replace(/\/+$/, "")}/${file.name}` : file.name;
        await uploadObject(bucketName, key, file);
      }
      setNotice(`Uploaded ${fileList.length} file${fileList.length === 1 ? "" : "s"}.`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Upload failed.");
    } finally {
      setUploading(false);
      if (fileInputRef.current) {
        fileInputRef.current.value = "";
      }
    }
  };

  const handleDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    setDragging(false);
    void handleFiles(e.dataTransfer.files);
  };

  const handleDelete = async (key: string) => {
    setError(null);
    setNotice(null);
    try {
      await deleteObject(bucketName, key);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : `Failed to delete ${key}.`);
    }
  };

  return (
    <div className="mx-auto max-w-6xl space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <Link
            to="/buckets"
            className="inline-flex items-center gap-1.5 text-xs font-medium text-indigo-600 hover:underline dark:text-indigo-400"
          >
            <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
            Back to Buckets
          </Link>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-slate-900 dark:text-white">
            {bucketName}
          </h1>
        </div>

        <div className="relative w-full max-w-xs">
          <Search
            className="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-slate-400"
            aria-hidden="true"
          />
          <input
            type="text"
            value={prefix}
            onChange={(e) => setPrefix(e.target.value)}
            placeholder="Filter by prefix..."
            className="w-full rounded-lg border border-slate-300 bg-white py-2 pl-9 pr-3 text-sm text-slate-900 outline-none focus:border-indigo-500 focus:ring-2 focus:ring-indigo-500/20 dark:border-slate-700 dark:bg-slate-900 dark:text-white"
          />
        </div>
      </div>

      <div
        onDragOver={(e) => {
          e.preventDefault();
          setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={handleDrop}
        className={`flex flex-col items-center justify-center rounded-2xl border-2 border-dashed p-8 text-center transition ${
          dragging
            ? "border-indigo-500 bg-indigo-50 dark:bg-indigo-500/10"
            : "border-slate-300 bg-white hover:border-indigo-400 dark:border-slate-700 dark:bg-slate-900/50"
        }`}
      >
        <UploadCloud className="h-8 w-8 text-indigo-500" aria-hidden="true" />
        <p className="mt-2 text-sm font-medium text-slate-900 dark:text-white">
          {uploading ? "Uploading..." : "Drag and drop files here to upload"}
        </p>
        <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
          Files are stored atomically with MD5 & SHA-256 verification.
        </p>
        <input
          ref={fileInputRef}
          type="file"
          multiple
          onChange={(e) => void handleFiles(e.target.files)}
          className="sr-only"
          aria-label="Upload files"
        />
        <button
          type="button"
          disabled={uploading}
          onClick={() => fileInputRef.current?.click()}
          className="mt-4 rounded-lg border border-slate-300 bg-slate-50 px-4 py-1.5 text-xs font-medium text-slate-700 transition hover:bg-slate-100 disabled:opacity-60 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
        >
          Choose Files
        </button>
      </div>

      {notice && (
        <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-sm text-emerald-700 dark:text-emerald-200">
          {notice}
        </div>
      )}
      {error && (
        <div
          role="alert"
          className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-sm text-rose-700 dark:text-rose-200"
        >
          {error}
        </div>
      )}

      <div className="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm dark:border-slate-800 dark:bg-slate-900/60">
        {loading ? (
          <div className="p-8 text-center text-sm text-slate-500 dark:text-slate-400">
            Loading objects...
          </div>
        ) : objects.length === 0 ? (
          <div className="p-10 text-center">
            <FileText className="mx-auto h-8 w-8 text-slate-400" aria-hidden="true" />
            <p className="mt-3 text-sm font-medium text-slate-700 dark:text-slate-200">
              No objects found
            </p>
            <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
              Drop a file above to add your first object.
            </p>
          </div>
        ) : (
          <table className="w-full text-left text-sm">
            <thead className="border-b border-slate-200 bg-slate-50 text-xs font-semibold uppercase tracking-wider text-slate-500 dark:border-slate-800 dark:bg-slate-950/60 dark:text-slate-400">
              <tr>
                <th className="px-5 py-3">Key</th>
                <th className="px-5 py-3">Size</th>
                <th className="px-5 py-3">ETag</th>
                <th className="px-5 py-3">Last Modified</th>
                <th className="px-5 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
              {objects.map((obj) => (
                <tr key={obj.key} className="hover:bg-slate-50 dark:hover:bg-slate-800/40">
                  <td className="px-5 py-3 font-mono text-xs text-slate-900 dark:text-white">
                    {obj.key}
                  </td>
                  <td className="px-5 py-3 text-slate-600 dark:text-slate-300">
                    {formatBytes(obj.size)}
                  </td>
                  <td className="px-5 py-3 font-mono text-xs text-slate-500 dark:text-slate-400">
                    {obj.etag.slice(0, 12)}…
                  </td>
                  <td className="px-5 py-3 text-slate-500 dark:text-slate-400">
                    {new Date(obj.last_modified).toLocaleString()}
                  </td>
                  <td className="px-5 py-3 text-right">
                    <div className="inline-flex items-center gap-2">
                      <a
                        href={objectDownloadUrl(bucketName, obj.key)}
                        download
                        className="inline-flex items-center gap-1 rounded-md border border-slate-200 px-2.5 py-1 text-xs font-medium text-indigo-600 transition hover:bg-indigo-50 dark:border-slate-700 dark:text-indigo-400 dark:hover:bg-indigo-500/10"
                      >
                        <Download className="h-3.5 w-3.5" aria-hidden="true" />
                        Download
                      </a>
                      <button
                        type="button"
                        onClick={() => void handleDelete(obj.key)}
                        aria-label={`Delete object ${obj.key}`}
                        className="inline-flex items-center gap-1 rounded-md border border-slate-200 px-2.5 py-1 text-xs font-medium text-rose-600 transition hover:bg-rose-50 dark:border-slate-700 dark:text-rose-400 dark:hover:bg-rose-500/10"
                      >
                        <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                        Delete
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
