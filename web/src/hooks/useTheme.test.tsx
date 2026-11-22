import { render, screen, fireEvent, act } from "@testing-library/react";
import { describe, it, expect, beforeEach } from "vitest";
import { ThemeSwitcher } from "../components/ThemeSwitcher";

const KEY = "ferriage-theme";

function darkMedia(matches: boolean) {
  Object.defineProperty(window, "matchMedia", {
    value: (query: string) =>
      query === "(prefers-color-scheme: dark)"
        ? {
            matches,
            media: query,
            onchange: null,
            addEventListener: () => {},
            removeEventListener: () => {},
            addListener: () => {},
            removeListener: () => {},
            dispatchEvent: () => false,
          }
        : {
            matches: false,
            media: query,
            onchange: null,
            addEventListener: () => {},
            removeEventListener: () => {},
            addListener: () => {},
            removeListener: () => {},
            dispatchEvent: () => false,
          },
    writable: true,
  });
}

// Radix DropdownMenu opens on Enter/Space keydown in jsdom
// (pointer events need real layout); keyboard activation is
// the accessible path anyway.
async function openMenu() {
  const btn = screen.getByTestId("theme-switcher");
  await act(async () => {
    fireEvent.keyDown(btn, { key: "Enter", code: "Enter" });
  });
  return screen.getByTestId("theme-menu");
}

describe("ThemeSwitcher / useTheme", () => {
  beforeEach(() => {
    window.localStorage.clear();
    document.documentElement.classList.remove("dark");
    darkMedia(false);
  });

  it("defaults to system (light when OS is light) and toggles .dark", async () => {
    render(<ThemeSwitcher />);
    expect(document.documentElement.classList.contains("dark")).toBe(false);
    await openMenu();
    await act(async () => {
      fireEvent.click(screen.getByTestId("theme-dark"));
    });
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(window.localStorage.getItem(KEY)).toBe("dark");
    // Selecting an item closes the menu (Radix default) — reopen.
    await openMenu();
    await act(async () => {
      fireEvent.click(screen.getByTestId("theme-light"));
    });
    expect(document.documentElement.classList.contains("dark")).toBe(false);
    expect(window.localStorage.getItem(KEY)).toBe("light");
  });

  it("system preference follows a dark OS", () => {
    darkMedia(true);
    render(<ThemeSwitcher />);
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });

  it("a stored dark preference wins over a light OS", () => {
    window.localStorage.setItem(KEY, "dark");
    darkMedia(false);
    render(<ThemeSwitcher />);
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });
});
