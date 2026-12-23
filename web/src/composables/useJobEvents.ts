// useJobEvents subscribes to a job's (or synthetic library task's) SSE stream
// with Last-Event-ID resume and reconnect, per the contract's house pattern.
import { onBeforeUnmount, ref, watch, type Ref } from "vue";
import { eventStream } from "../api/client";

export interface JobEvent {
  kind?: string;
  sequence?: number;
  stage?: string;
  url?: string;
  itemRef?: string;
  written?: number;
  total?: number;
  attempt?: number;
  reason?: string;
  detail?: string;
  error?: { code?: string; message?: string };
  summary?: { total?: number; done?: number; failed?: number; skipped?: number };
  state?: string;
  domains?: string[];
  receivedAt?: string;
}

export function useJobEvents(jobId: Ref<string | null>, pathPrefix = "/api/v1/jobs") {
  const events = ref<JobEvent[]>([]);
  const connected = ref(false);
  const ended = ref(false);
  let controller: AbortController | null = null;
  let lastId: string | undefined;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;
  let disposed = false;

  function stop(): void {
    if (retryTimer) clearTimeout(retryTimer);
    retryTimer = null;
    if (controller) controller.abort();
    controller = null;
    connected.value = false;
  }

  function connect(): void {
    const id = jobId.value;
    stop();
    if (!id || disposed) return;
    controller = new AbortController();
    const { url, headers } = eventStream(`${pathPrefix}/${encodeURIComponent(id)}/events`, lastId);
    fetch(url, { headers, signal: controller.signal })
      .then(async (res) => {
        if (!res.ok || !res.body) {
          connected.value = false;
          return;
        }
        connected.value = true;
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buf = "";
        for (;;) {
          const { done, value } = await reader.read();
          if (done) break;
          buf += decoder.decode(value, { stream: true });
          let sep: number;
          while ((sep = buf.indexOf("\n\n")) >= 0) {
            const frame = buf.slice(0, sep);
            buf = buf.slice(sep + 2);
            handleFrame(frame);
          }
        }
      })
      .catch(() => {
        /* abort or transient network error; reconnect below if not ended */
      })
      .finally(() => {
        connected.value = false;
        if (!disposed && !ended.value && jobId.value === id) {
          retryTimer = setTimeout(connect, 1500);
        }
      });
  }

  function handleFrame(frame: string): void {
    let data: string | null = null;
    let id: string | null = null;
    for (const line of frame.split("\n")) {
      if (line.startsWith("data: ")) data = line.slice(6);
      else if (line.startsWith("id: ")) id = line.slice(4);
    }
    if (id) lastId = id;
    if (!data) return;
    try {
      const ev = JSON.parse(data) as JobEvent;
      ev.receivedAt = new Date().toTimeString().slice(0, 8);
      events.value.push(ev);
      if ((ev.kind === "summary" || ev.kind === "state") && ev.state) {
        ended.value = true;
      }
    } catch {
      /* malformed frame: skip */
    }
  }

  watch(jobId, () => {
    events.value = [];
    ended.value = false;
    lastId = undefined;
    connect();
  });
  connect();

  onBeforeUnmount(() => {
    disposed = true;
    stop();
  });

  return { events, connected, ended };
}
