import { describe, it, expect, beforeEach } from "vitest";
import { getStoredSidebarOpen, persistSidebarOpen } from "./sidebarState";

describe("sidebarState", () => {
  beforeEach(() => {
    window.localStorage.clear();
    document.cookie = "sidebar_state=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/";
  });

  it("defaults to open when nothing is stored", () => {
    expect(getStoredSidebarOpen()).toBe(true);
  });

  it("localStorage wins over the cookie", () => {
    document.cookie = "sidebar_state=true; path=/";
    persistSidebarOpen(false);
    expect(getStoredSidebarOpen()).toBe(false);
  });

  it("reads the shadcn cookie when localStorage is absent", () => {
    document.cookie = "sidebar_state=false; path=/";
    expect(getStoredSidebarOpen()).toBe(false);
  });

  it("persistSidebarOpen writes localStorage", () => {
    persistSidebarOpen(false);
    expect(window.localStorage.getItem("ferriage:sidebar:open")).toBe("false");
    expect(getStoredSidebarOpen()).toBe(false);
  });
});
