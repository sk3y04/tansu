import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h } from "vue";
import { useAppState } from "../composables/useAppState";
import EncodeView from "./EncodeView.vue";

interface SelectOption {
  value: string;
  label: string;
}

const getMock = vi.fn();
const postMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    GET: (...args: unknown[]) => getMock(...args),
    POST: (...args: unknown[]) => postMock(...args),
  },
  hasToken: () => false,
  eventStream: (path: string) => ({ url: path, headers: {} }),
}));

const PeSelectStub = defineComponent({
  name: "PeSelect",
  props: {
    modelValue: { type: String, default: "" },
    options: { type: Array as () => SelectOption[], default: () => [] },
    id: { type: String, default: undefined },
    ariaLabel: { type: String, default: undefined },
    disabled: { type: Boolean, default: false },
  },
  emits: ["update:modelValue"],
  setup(props, { emit }) {
    return () =>
      h(
        "select",
        {
          id: props.id,
          "aria-label": props.ariaLabel,
          value: props.modelValue,
          disabled: props.disabled,
          onChange: (event: Event) => {
            emit("update:modelValue", (event.target as HTMLSelectElement).value);
          },
        },
        props.options.map((opt) => h("option", { key: opt.value, value: opt.value }, opt.label)),
      );
  },
});

function ok(data: unknown, status = 200) {
  return { data, error: undefined, response: { ok: status >= 200 && status < 300, status } };
}

function mountEncodeView() {
  return mount(EncodeView, {
    global: {
      stubs: {
        PeSelect: PeSelectStub,
        PeIcon: true,
        PeLogViewer: true,
        PeDock: { template: "<div><slot name='tabs' /><slot name='actions' /><slot /></div>" },
      },
    },
  });
}

beforeEach(() => {
  const { activeView } = useAppState();
  activeView.value = "encode";
  const target = document.createElement("div");
  target.id = "pe-toolbar-controls";
  document.body.appendChild(target);
  postMock.mockResolvedValue(ok({ dryRun: true, commands: [] }, 202));
});

afterEach(() => {
  getMock.mockReset();
  postMock.mockReset();
  document.body.innerHTML = "";
});

describe("EncodeView device detection", () => {
  it("lists detected devices and labels multi-GPU auto selection", async () => {
    getMock.mockImplementation((path: string) => {
      if (path === "/api/v1/encode/backends") {
        return Promise.resolve(
          ok({
            backends: [
              { name: "qsv", available: true, devices: ["/dev/dri/renderD128", "/dev/dri/renderD129"] },
              { name: "amf", available: false, reason: "not reported by this ffmpeg build" },
              { name: "nvenc", available: false, reason: "not reported by this ffmpeg build" },
              { name: "x264", available: false, reason: "not reported by this ffmpeg build" },
            ],
          }),
        );
      }
      if (path === "/api/v1/files/roots") {
        return Promise.resolve(
          ok({
            roots: [
              { id: "downloads", label: "Downloads", default: true },
              { id: "home", label: "Home" },
              { id: "host", label: "Host" },
            ],
          }),
        );
      }
      if (path === "/api/v1/files") return Promise.resolve(ok({ entries: [] }));
      if (path === "/api/v1/encode/jobs") return Promise.resolve(ok({ jobs: [] }));
      return Promise.resolve(ok({}));
    });

    const wrapper = mountEncodeView();
    await flushPromises();

    const select = wrapper.find("#enc-device");
    expect((select.element as HTMLSelectElement).disabled).toBe(false);
    const labels = select.findAll("option").map((o) => o.text());
    expect(labels).toEqual([
      "Auto (all 2 detected)",
      "/dev/dri/renderD128",
      "/dev/dri/renderD129",
    ]);
    expect(wrapper.find(".enc-warn-text").exists()).toBe(false);
    wrapper.unmount();
  });

  it("switches file roots, navigates folders, and selects the open folder", async () => {
    getMock.mockImplementation((path: string, opts?: { params?: { query?: { root?: string; dir?: string } } }) => {
      if (path === "/api/v1/encode/backends") {
        return Promise.resolve(
          ok({
            backends: [{ name: "qsv", available: true, devices: ["/dev/dri/renderD128"] }],
          }),
        );
      }
      if (path === "/api/v1/files/roots") {
        return Promise.resolve(
          ok({
            roots: [
              { id: "downloads", label: "Downloads", default: true },
              { id: "host", label: "Host" },
            ],
          }),
        );
      }
      if (path === "/api/v1/files") {
        const query = opts?.params?.query;
        if (query?.root === "host" && query?.dir === "host-mnt") {
          return Promise.resolve(
            ok({
              root: "host",
              dir: "host-mnt",
              entries: [{ id: "host-clip", name: "movie.mkv", isDir: false, mediaKind: "video" }],
            }),
          );
        }
        if (query?.root === "host") {
          return Promise.resolve(
            ok({
              root: "host",
              entries: [{ id: "host-mnt", name: "mnt", isDir: true }],
            }),
          );
        }
        return Promise.resolve(ok({ root: "downloads", entries: [] }));
      }
      if (path === "/api/v1/encode/jobs") return Promise.resolve(ok({ jobs: [] }));
      return Promise.resolve(ok({}));
    });

    const wrapper = mountEncodeView();
    await flushPromises();

    const rootTabs = wrapper.findAll(".enc-root-tab");
    expect(rootTabs.map((b) => b.text())).toEqual(["Downloads", "Host"]);

    await rootTabs[1].trigger("click");
    await flushPromises();

    expect(wrapper.find(".enc-crumb").text()).toBe("Host");
    const openBtn = wrapper.find(".enc-open-dir");
    expect(openBtn.exists()).toBe(true);
    await openBtn.trigger("click");
    await flushPromises();

    const useFolderBtn = wrapper.findAll(".enc-source-head-actions button").find((b) => b.text() === "Use folder");
    expect(useFolderBtn).toBeDefined();
    await useFolderBtn!.trigger("click");
    await flushPromises();

    expect(wrapper.find(".enc-selected-bar").text()).toContain("mnt");
    wrapper.unmount();
  });

  it("shows missing-device guidance and re-probes backends on Refresh", async () => {
    getMock.mockImplementation((path: string) => {
      if (path === "/api/v1/encode/backends") {
        return Promise.resolve(
          ok({
            backends: [
              {
                name: "qsv",
                available: true,
                reason: "no /dev/dri render nodes detected (pass /dev/dri if running in Docker)",
              },
              { name: "amf", available: false, reason: "not reported by this ffmpeg build" },
              { name: "nvenc", available: false, reason: "not reported by this ffmpeg build" },
              { name: "x264", available: false, reason: "not reported by this ffmpeg build" },
            ],
          }),
        );
      }
      if (path === "/api/v1/files/roots") {
        return Promise.resolve(ok({ roots: [{ id: "downloads", label: "Downloads", default: true }] }));
      }
      if (path === "/api/v1/files") return Promise.resolve(ok({ entries: [] }));
      if (path === "/api/v1/encode/jobs") return Promise.resolve(ok({ jobs: [] }));
      return Promise.resolve(ok({}));
    });

    const wrapper = mountEncodeView();
    await flushPromises();

    const select = wrapper.find("#enc-device");
    expect((select.element as HTMLSelectElement).disabled).toBe(true);
    expect(select.findAll("option").map((o) => o.text())).toEqual(["Auto / none detected"]);
    expect(wrapper.find(".enc-warn-text").text()).toContain("/dev/dri");

    const backendCallsBefore = getMock.mock.calls.filter(
      (call) => call[0] === "/api/v1/encode/backends",
    ).length;
    const refreshBtn = document.querySelector("#pe-toolbar-controls button") as HTMLButtonElement | null;
    expect(refreshBtn).not.toBeNull();
    refreshBtn?.click();
    await flushPromises();

    const backendCallsAfter = getMock.mock.calls.filter(
      (call) => call[0] === "/api/v1/encode/backends",
    ).length;
    expect(backendCallsAfter).toBe(backendCallsBefore + 1);
    wrapper.unmount();
  });
});
