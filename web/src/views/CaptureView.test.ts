import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h } from "vue";
import CaptureView from "./CaptureView.vue";

interface SelectOption {
  value: string;
  label: string;
}

const extractors = [
  {
    id: "general",
    label: "General",
    summary: "yt-dlp + native routing",
    description: "General capture.",
    urlPlaceholder: "https://...",
    urlHelp: "Auto-selects the best extractor.",
    cookieRequirement: "none",
    requiredTools: ["yt-dlp"],
    options: [
      {
        key: "quality",
        label: "Quality",
        type: "select",
        choices: [
          { value: "", label: "Default" },
          { value: "720", label: "720p" },
        ],
      },
      { key: "maxItems", label: "Max items", type: "number" },
      { key: "audioOnly", label: "Audio only", type: "boolean" },
    ],
  },
  {
    id: "twitter",
    label: "X / Twitter",
    summary: "Profiles, posts, hashtags",
    description: "Native GraphQL extractor.",
    urlPlaceholder: "https://x.com/user or #hashtag",
    urlHelp: "Accepts x.com/twitter.com URLs or #tag forms.",
    cookieRequirement: "required",
    cookieDomains: ["x.com", "twitter.com"],
    cookieNames: ["auth_token", "ct0"],
    options: [
      { key: "maxItems", label: "Post limit", type: "number" },
      { key: "includePosts", label: "Save post text", type: "boolean" },
    ],
  },
  {
    id: "reddit",
    label: "Reddit",
    summary: "Subreddits and user profiles",
    description: "Native Reddit extractor.",
    urlPlaceholder: "https://www.reddit.com/r/subreddit",
    urlHelp: "Accepts subreddit and user URLs.",
    cookieRequirement: "optional",
    cookieDomains: ["reddit.com"],
    options: [
      { key: "maxItems", label: "Post limit", type: "number" },
      { key: "includePosts", label: "Save post text", type: "boolean" },
    ],
  },
  {
    id: "instagram",
    label: "Instagram",
    summary: "Profiles, posts, reels, stories",
    description: "Native Instagram extractor.",
    urlPlaceholder: "https://www.instagram.com/username/",
    cookieRequirement: "required",
    cookieDomains: ["instagram.com"],
    cookieNames: ["sessionid"],
    options: [],
  },
  {
    id: "album",
    label: "Album",
    summary: "Album pages and listings",
    description: "Native album extractor.",
    urlPlaceholder: "https://.../a/<id>",
    cookieRequirement: "none",
    options: [{ key: "maxItems", label: "File limit", type: "number" }],
  },
];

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
          onChange: (event: Event) => {
            emit("update:modelValue", (event.target as HTMLSelectElement).value);
          },
        },
        props.options.map((opt) => h("option", { key: opt.value, value: opt.value }, opt.label)),
      );
  },
});

const PeDialogStub = {
  name: "PeDialog",
  props: {
    open: { type: Boolean, default: false },
  },
  emits: ["update:open"],
  setup(props: { open?: boolean }, { slots }: { slots: Record<string, (() => unknown) | undefined> }) {
    return () =>
      props.open
        ? h("div", { class: "pe-dialog-stub" }, [
            h("div", { class: "dialog-title" }, slots.title?.() as never),
            h("div", { class: "dialog-body" }, slots.default?.() as never),
            h("div", { class: "dialog-actions" }, slots.actions?.() as never),
          ])
        : null;
  },
};

function ok(data: unknown, status = 200) {
  return { data, error: undefined, response: { ok: status >= 200 && status < 300, status } };
}

beforeEach(() => {
  const target = document.createElement("div");
  target.id = "pe-toolbar-controls";
  document.body.appendChild(target);
  getMock.mockImplementation((path: string) => {
    if (path === "/api/v1/extractors") return Promise.resolve(ok({ extractors }));
    if (path === "/api/v1/settings") {
      return Promise.resolve(ok({ quality: "best", concurrency: 4, outputLayout: "flat" }));
    }
    if (path === "/api/v1/cookies") {
      return Promise.resolve(
        ok({
          total: 1,
          domains: [{ domain: ".x.com", count: 1, names: ["auth_token"] }],
        }),
      );
    }
    return Promise.resolve(ok({}));
  });
  postMock.mockImplementation((path: string) => {
    if (path === "/api/v1/jobs") return Promise.resolve(ok({ jobId: "job-1", status: "queued" }, 202));
    return Promise.resolve(ok({ jobId: "task-1", status: "running" }, 202));
  });
});

afterEach(() => {
  getMock.mockReset();
  postMock.mockReset();
  document.body.innerHTML = "";
});

async function mountCapture() {
  const wrapper = mount(CaptureView, {
    global: {
      stubs: {
        Teleport: true,
        PeSelect: PeSelectStub,
        PeDialog: PeDialogStub,
      },
    },
  });
  await flushPromises();
  return wrapper;
}

describe("CaptureView unified inline composer", () => {
  it("renders inline options and auto-detects X / Twitter from the URL", async () => {
    const wrapper = await mountCapture();
    expect(wrapper.text()).toContain("Quality");
    expect(wrapper.text()).toContain("Audio only");

    const input = wrapper.get('input[aria-label="URL to capture"]');
    await input.setValue("https://x.com/example");

    expect(wrapper.text()).toContain("Auto (X / Twitter)");
    expect(wrapper.text()).toContain("Post limit");
    expect(wrapper.text()).toContain("Save post text");
    expect(wrapper.text()).toContain("X / Twitter needs cookie: ct0");
  });

  it("opens in-place quick cookie import dialog without leaving Capture", async () => {
    const wrapper = await mountCapture();
    await wrapper.get('input[aria-label="URL to capture"]').setValue("https://x.com/example");

    const importBtn = wrapper.findAll("button").find((b) => b.text() === "Import cookies");
    expect(importBtn).toBeDefined();
    await importBtn!.trigger("click");

    expect(wrapper.find(".pe-dialog-stub").exists()).toBe(true);
    expect(wrapper.text()).toContain("Import cookies");
  });

  it("warns on mismatch when an explicit extractor is forced and offers Switch to Auto", async () => {
    const wrapper = await mountCapture();
    await wrapper.get('select[aria-label="Extractor"]').setValue("twitter");
    await wrapper.get('input[aria-label="URL to capture"]').setValue("https://www.reddit.com/r/golang");

    expect(wrapper.text()).toContain("URL doesn't match the forced X / Twitter extractor.");
    expect(wrapper.get("button.pe-btn-primary").attributes("disabled")).toBeDefined();

    await wrapper.findAll("button").find((b) => b.text() === "Switch to Auto")!.trigger("click");
    expect(wrapper.text()).not.toContain("URL doesn't match");
    expect(wrapper.text()).toContain("Auto (Reddit)");
    expect(wrapper.get("button.pe-btn-primary").attributes("disabled")).toBeUndefined();
  });

  it("submits only the active extractor's options", async () => {
    const wrapper = await mountCapture();
    await wrapper.get('input[aria-label="URL to capture"]').setValue("https://x.com/example");
    await wrapper.get("#cap-opt-maxItems").setValue("25");
    await wrapper.get('input[type="checkbox"]').setValue(true);
    await wrapper.get("button.pe-btn-primary").trigger("click");
    await flushPromises();

    expect(postMock).toHaveBeenCalledWith(
      "/api/v1/jobs",
      expect.objectContaining({
        body: expect.objectContaining({
          urls: ["https://x.com/example"],
          extractor: "twitter",
          maxItems: 25,
          includePosts: true,
        }),
      }),
    );
    const call = postMock.mock.calls[0] as [string, { body: Record<string, unknown> }];
    expect(call[1].body).not.toHaveProperty("quality");
    expect(call[1].body).not.toHaveProperty("audioOnly");
  });
});

describe("CaptureView download folder", () => {
  function mockFolders(
    entriesByDir: Record<string, unknown[]>,
    roots: { id: string; label: string; default?: boolean }[] = [
      { id: "downloads", label: "Downloads", default: true },
    ],
  ): void {
    getMock.mockImplementation(
      (path: string, opts?: { params?: { query?: { root?: string; dir?: string } } }) => {
        if (path === "/api/v1/extractors") return Promise.resolve(ok({ extractors }));
        if (path === "/api/v1/settings") {
          return Promise.resolve(ok({ quality: "best", concurrency: 4, outputLayout: "flat" }));
        }
        if (path === "/api/v1/cookies") {
          return Promise.resolve(ok({ total: 0, domains: [] }));
        }
        if (path === "/api/v1/files/roots") return Promise.resolve(ok({ roots }));
        if (path === "/api/v1/files") {
          const root = opts?.params?.query?.root ?? "downloads";
          const dir = opts?.params?.query?.dir ?? "";
          const key = root === "downloads" ? dir : `${root}:${dir}`;
          return Promise.resolve(ok({ root, entries: entriesByDir[key] ?? [] }));
        }
        return Promise.resolve(ok({}));
      },
    );
  }

  it("submits the selected folder and browses nested directories", async () => {
    mockFolders({
      "": [
        { id: "dir-movies", name: "movies", isDir: true },
        { id: "file-1", name: "clip.mp4", isDir: false },
      ],
      "dir-movies": [{ id: "dir-clips", name: "clips", isDir: true }],
    });
    const wrapper = await mountCapture();
    await wrapper.get('input[aria-label="URL to capture"]').setValue("https://example.com/v");

    await wrapper.get('button[aria-label="Choose folder"]').trigger("click");
    await flushPromises();
    expect(wrapper.find(".cap-folder-item").exists()).toBe(true);
    await wrapper
      .findAll(".cap-folder-item")
      .find((item) => item.text().includes("movies"))!
      .trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("clips");

    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Download here")!
      .trigger("click");
    expect(wrapper.text()).toContain("Downloads / movies");

    await wrapper.get("button.pe-btn-primary").trigger("click");
    await flushPromises();
    expect(postMock).toHaveBeenCalledWith(
      "/api/v1/jobs",
      expect.objectContaining({
        body: expect.objectContaining({ folderId: "dir-movies" }),
      }),
    );
  });

  it("creates a new folder in the picker and selects it", async () => {
    mockFolders({});
    postMock.mockImplementation((path: string) => {
      if (path === "/api/v1/files/folders") {
        return Promise.resolve(ok({ id: "dir-new", name: "new folder", isDir: true }, 201));
      }
      return Promise.resolve(ok({ jobId: "job-1", status: "queued" }, 202));
    });
    const wrapper = await mountCapture();
    await wrapper.get('input[aria-label="URL to capture"]').setValue("https://example.com/v");

    await wrapper.get('button[aria-label="Choose folder"]').trigger("click");
    await flushPromises();
    await wrapper.get('input[aria-label="New folder name"]').setValue("new folder");
    await wrapper
      .findAll("button")
      .find((button) => button.text() === "New folder")!
      .trigger("click");
    await flushPromises();

    expect(postMock).toHaveBeenCalledWith(
      "/api/v1/files/folders",
      expect.objectContaining({ body: { parent: "downloads", name: "new folder" } }),
    );
    expect(wrapper.findAll(".cap-folder-crumb").map((crumb) => crumb.text())).toContain("new folder");

    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Download here")!
      .trigger("click");
    await wrapper.get("button.pe-btn-primary").trigger("click");
    await flushPromises();
    expect(postMock).toHaveBeenCalledWith(
      "/api/v1/jobs",
      expect.objectContaining({
        body: expect.objectContaining({ folderId: "dir-new" }),
      }),
    );
  });

  it("switches to an extra configured host root", async () => {
    mockFolders(
      { "media:": [{ id: "dir-host-movies", name: "Movies", isDir: true }] },
      [
        { id: "downloads", label: "Downloads", default: true },
        { id: "media", label: "media" },
      ],
    );
    const wrapper = await mountCapture();
    await wrapper.get('input[aria-label="URL to capture"]').setValue("https://example.com/v");

    await wrapper.get('button[aria-label="Choose folder"]').trigger("click");
    await flushPromises();
    const locations = wrapper.get('[aria-label="Download locations"]');
    await locations
      .findAll(".cap-folder-root")
      .find((button) => button.text() === "media")!
      .trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("Movies");

    await wrapper
      .findAll("button")
      .find((button) => button.text() === "Download here")!
      .trigger("click");
    expect(wrapper.text()).toContain("media");

    await wrapper.get("button.pe-btn-primary").trigger("click");
    await flushPromises();
    expect(postMock).toHaveBeenCalledWith(
      "/api/v1/jobs",
      expect.objectContaining({
        body: expect.objectContaining({ folderId: "media" }),
      }),
    );
  });
});
