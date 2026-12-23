import { describe, it, expect, beforeEach } from "vitest";
import { getLogTail, setLogTail } from "./logTail";

describe("logTail §4.1 L-series", () => {
  beforeEach(() => window.localStorage.clear());

  it("L1 default 500 unset", () => {
    expect(getLogTail("demo", undefined, "app")).toBe(500);
  });

  it("L2 round-trip per peer::stack::svc, peers isolated", () => {
    setLogTail("demo", undefined, "app", 5000);
    expect(getLogTail("demo", undefined, "app")).toBe(5000);
    expect(getLogTail("demo", "http://p1:8080", "app")).toBe(500);
    expect(getLogTail("web", undefined, "app")).toBe(500);
    setLogTail("demo", "http://p1:8080", "app", 200);
    expect(getLogTail("demo", "http://p1:8080", "app")).toBe(200);
    expect(getLogTail("demo", undefined, "app")).toBe(5000);
  });

  it("L3 garbage JSON / out-of-set value -> 500", () => {
    window.localStorage.setItem("ferriage:logs-tail", "not json");
    expect(getLogTail("demo", undefined, "app")).toBe(500);
    window.localStorage.setItem(
      "ferriage:logs-tail",
      JSON.stringify({ "local::demo::app": 999 }),
    );
    expect(getLogTail("demo", undefined, "app")).toBe(500);
  });
});
