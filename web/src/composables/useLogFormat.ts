import type { LogLine } from "../components/PeLogViewer.vue";
import { formatBytes } from "./useFormat";
import type { JobEvent } from "./useJobEvents";

export function formatJobEventPayload(ev: JobEvent): string {
  const parts: string[] = [];
  if (ev.stage) parts.push(`stage=${ev.stage}`);
  if (ev.state) parts.push(`state=${ev.state}`);
  if (ev.url) parts.push(ev.url);
  if (ev.itemRef) parts.push(ev.itemRef);
  if (typeof ev.written === "number" && ev.written > 0) {
    parts.push(
      ev.total ? `${formatBytes(ev.written)} / ${formatBytes(ev.total)}` : formatBytes(ev.written),
    );
  }
  if (ev.reason) parts.push(ev.reason);
  if (ev.detail) parts.push(ev.detail);
  if (ev.domains?.length) parts.push(`domains=${ev.domains.join(",")}`);
  if (ev.error) parts.push(`${ev.error.code ?? "error"}: ${ev.error.message ?? ""}`);
  return parts.join(" ");
}

export function jobEventLevel(ev: JobEvent): LogLine["level"] {
  if (ev.error || ev.state === "failed") return "error";
  if (ev.kind === "warning" || ev.kind === "cookie_consent" || ev.state === "cancelled") {
    return "warn";
  }
  if (ev.kind === "item_done" || ev.state === "completed") return "ok";
  return "info";
}

export function jobEventsToLogLines(
  events: JobEvent[],
  warnings?: string[],
  error?: { code?: string; message?: string } | null,
): LogLine[] {
  const lines: LogLine[] = events.map((ev, idx) => ({
    id: ev.sequence !== undefined ? `seq-${ev.sequence}-${idx}` : `ev-${idx}`,
    timestamp: ev.receivedAt ?? "--:--:--",
    seq: ev.sequence,
    tag: ev.kind ?? "event",
    text: formatJobEventPayload(ev),
    level: jobEventLevel(ev),
  }));

  (warnings ?? []).forEach((warn, i) => {
    lines.push({
      id: `warn-${i}`,
      tag: "warning",
      text: warn,
      level: "warn",
    });
  });

  if (error) {
    lines.push({
      id: "job-error",
      tag: "error",
      text: `${error.code ?? "error"}: ${error.message ?? ""}`.trim(),
      level: "error",
    });
  }

  return lines;
}
