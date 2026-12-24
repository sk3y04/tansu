import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import { nextTick } from "vue";
import PeDock from "./PeDock.vue";
import PeLogViewer, { type LogLine } from "./PeLogViewer.vue";

function makeLine(idx: number, level: LogLine["level"] = "info"): LogLine {
  return {
    id: `l-${idx}`,
    timestamp: "12:00:00",
    seq: idx,
    tag: level === "error" ? "error" : "progress",
    text: `line ${idx}`,
    level,
  };
}

describe("PeLogViewer", () => {
  it("follows the latest line by default and pauses when user scrolls up", async () => {
    const wrapper = mount(PeLogViewer, {
      props: { lines: [makeLine(1), makeLine(2)] },
    });

    const viewport = wrapper.get('[data-testid="log-viewport"]').element as HTMLElement;
    Object.defineProperty(viewport, "scrollHeight", { value: 600, configurable: true });
    Object.defineProperty(viewport, "clientHeight", { value: 200, configurable: true });
    viewport.scrollTop = 400;

    // Adding a new line while following keeps scroll pinned to bottom
    await wrapper.setProps({ lines: [makeLine(1), makeLine(2), makeLine(3)] });
    await nextTick();
    expect(viewport.scrollTop).toBe(600);

    // Manually scrolling up pauses Follow and reveals Jump to latest
    viewport.scrollTop = 100;
    await wrapper.get('[data-testid="log-viewport"]').trigger("scroll");
    expect(wrapper.find('[data-testid="log-jump-latest"]').exists()).toBe(true);

    // New lines increment unread count instead of yanking scroll position
    await wrapper.setProps({ lines: [makeLine(1), makeLine(2), makeLine(3), makeLine(4)] });
    await nextTick();
    expect(viewport.scrollTop).toBe(100);
    expect(wrapper.get('[data-testid="log-jump-latest"]').text()).toContain("1 new");

    // Clicking Jump to latest re-enables Follow and scrolls to bottom
    await wrapper.get('[data-testid="log-jump-latest"]').trigger("click");
    await nextTick();
    expect(viewport.scrollTop).toBe(600);
    expect(wrapper.find('[data-testid="log-jump-latest"]').exists()).toBe(false);
  });

  it("filters log output by severity and text", async () => {
    const wrapper = mount(PeLogViewer, {
      props: {
        lines: [
          makeLine(1, "info"),
          makeLine(2, "warn"),
          makeLine(3, "error"),
        ],
      },
    });
    expect(wrapper.findAll(".log-line")).toHaveLength(3);

    await wrapper.findAll("button").find((b) => b.text().includes("Warnings"))!.trigger("click");
    expect(wrapper.findAll(".log-line")).toHaveLength(2);

    await wrapper.get('input[aria-label="Filter log output"]').setValue("line 3");
    expect(wrapper.findAll(".log-line")).toHaveLength(1);
    expect(wrapper.text()).toContain("line 3");
  });
});

describe("PeDock", () => {
  it("resizes via keyboard, collapses, and resets on double-click", async () => {
    const wrapper = mount(PeDock, {
      props: { storageKey: "pe.dock.test.unique", defaultHeight: 240, minHeight: 120 },
      slots: {
        tabs: '<button type="button" class="pe-tab pe-tab-active">Output</button>',
        default: "<div>body</div>",
      },
    });

    const shell = wrapper.get(".pe-dock-shell");
    expect(shell.attributes("style")).toContain("height: 240px");

    const splitter = wrapper.get('[role="separator"]');
    await splitter.trigger("keydown", { key: "ArrowUp" });
    expect(shell.attributes("style")).toContain("height: 268px");

    await splitter.trigger("dblclick");
    expect(shell.attributes("style")).toContain("height: 240px");

    await wrapper.get('button[aria-label="Collapse panel"]').trigger("click");
    expect(shell.attributes("style")).toContain("height: 39px");

    await wrapper.get('[aria-label="Dock tabs"]').trigger("keydown", { key: "Enter" });
    expect(shell.attributes("style")).toContain("height: 240px");

    await wrapper.get('button[aria-label="Collapse panel"]').trigger("click");
    expect(shell.attributes("style")).toContain("height: 39px");

    await wrapper.get('button[aria-label="Expand panel"]').trigger("click");
    expect(shell.attributes("style")).toContain("height: 240px");
  });
});
