export function formatBytes(n?: number | null): string {
  if (n === undefined || n === null || !Number.isFinite(n) || n <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = n;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value.toFixed(unit === 0 ? 0 : value >= 100 ? 1 : 2)} ${units[unit]}`;
}

export function formatTimestamp(raw?: string | null): string {
  if (!raw) return "—";
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw;
  const pad = (v: number) => String(v).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function formatDateShort(raw?: string | null): string {
  if (!raw) return "—";
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw;
  const pad = (v: number) => String(v).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function formatDurationMs(ms?: number | null): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms) || ms < 0) return "—";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  const secs = Math.floor(ms / 1000);
  if (secs < 60) return `${(ms / 1000).toFixed(1)}s`;
  const mins = Math.floor(secs / 60);
  const remS = secs % 60;
  if (mins < 60) return `${mins}m ${String(remS).padStart(2, "0")}s`;
  const hrs = Math.floor(mins / 60);
  return `${hrs}h ${String(mins % 60).padStart(2, "0")}m`;
}

export function formatUptime(seconds?: number | null): string {
  if (seconds === undefined || seconds === null || !Number.isFinite(seconds) || seconds < 0) return "—";
  const s = Math.floor(seconds);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, "0")}s`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h ${String(m % 60).padStart(2, "0")}m`;
  const d = Math.floor(h / 24);
  return `${d}d ${String(h % 24).padStart(2, "0")}h`;
}

export function statusColorVar(status?: string | null): string {
  const s = (status ?? "").toLowerCase();
  if (["completed", "succeeded", "success", "verified", "seeding", "active", "ready", "ok", "reachable", "up_to_date"].includes(s)) {
    return "var(--ok)";
  }
  if (["paused", "queued", "partial", "pending", "interrupted", "warning", "degraded", "view_only", "disconnected", "skipped", "starting"].includes(s)) {
    return "var(--warn)";
  }
  if (["failed", "error", "cancelled", "canceled", "expired", "fail", "unreachable", "auth_error", "import_failed", "check_failed"].includes(s)) {
    return "var(--err)";
  }
  if (["running", "downloading", "metadata", "resolve", "collect", "process", "package", "enqueuing", "update_available"].includes(s)) {
    return "var(--accent)";
  }
  return "var(--text-2)";
}

export function statusTagClass(status?: string | null): string {
  const c = statusColorVar(status);
  if (c === "var(--ok)") return "pe-tag pe-tag--ok";
  if (c === "var(--warn)") return "pe-tag pe-tag--warn";
  if (c === "var(--err)") return "pe-tag pe-tag--err";
  if (c === "var(--accent)") return "pe-tag pe-tag--accent";
  return "pe-tag";
}

export function statusLabel(status?: string | null): string {
  if (!status) return "—";
  return status
    .replace(/_/g, " ")
    .replace(/^\w/, (c) => c.toUpperCase());
}

export function apiErrorMessage(status: number, error: unknown, fallback?: string): string {
  const e = error as { error?: { code?: string; message?: string } } | undefined;
  if (e?.error?.message) {
    return e.error.code ? `${e.error.code}: ${e.error.message}` : e.error.message;
  }
  return fallback ?? `Request failed (${status})`;
}

export function hostLabel(rawUrl?: string | null): string {
  if (!rawUrl) return "—";
  try {
    return new URL(rawUrl).hostname.replace(/^www\./, "");
  } catch {
    return rawUrl;
  }
}
