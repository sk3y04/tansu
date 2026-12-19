// useJobEvents subscribes to a job's SSE stream with Last-Event-ID resume and
// reconnect, per the contract's house pattern. It returns the live event log
// and connection state.
import { onBeforeUnmount, ref, watch, type Ref } from "vue";
import { eventStream } from "../api/client";

export interface JobEvent {
  kind?: string;
  sequence?: number;
  stage?: string;
  url?: string;
  written?: number;
  total?: number;
  attempt?: number;
  reason?: string;
  detail?: string;
  error?: { code?: string; message?: string };
  summary?: { total?: number; done?: number; failed?: number; skipped?: number };
  state?: string;
}

export function useJobEvents(jobId: Ref<string | null>) {
  const events = ref<JobEvent[]>([]);
  const connected = ref(false);
  const ended = ref(false);
  let controller: AbortController | null = null;
  let lastId: string | undefined;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;
  let disposed = false;

  function stop() {
    if (retryTimer) clearTimeout(retryTimer);
    retryTimer = null;
    if (controller) controller.abort();
    controller = null;
  }

  function connect() {
    const id = jobId.value;
    if (!id || disposed) return;
    stop();
    controller = new AbortController();
    const { url, headers } = eventStream(`/v1/jobs/${id}/events`, lastId);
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
        // Parse SSE frames incrementally; the server sends `id:`/`event:`/
        // `data:` lines and heartbeat comments.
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
        /* abort or network error; reconnect below */
      })
      .finally(() => {
        connected.value = false;
        if (!disposed && !ended.value) {
          retryTimer = setTimeout(connect, 1500);
        }
      });
  }

  function handleFrame(frame: string) {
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
      events.value.push(ev);
      if (ev.kind === "summary" && ev.state) ended.value = true;
    } catch {
      /* malformed frame: skip */
    }
  }

  // Reconnect whenever the watched job changes.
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