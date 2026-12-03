import { describe, it, expect, beforeEach } from "vitest";
import { getPin, setPin, readPins, listPins } from "./pins";

describe("pins", () => {
  beforeEach(() => window.localStorage.clear());

  it("round-trips a pin per (stack, peer, service)", () => {
    setPin("demo", undefined, "app", "pin.1");
    expect(getPin("demo", undefined, "app")).toBe("pin.1");
    expect(getPin("demo", "http://p1:8080", "app")).toBeNull();
    expect(getPin("web", undefined, "app")).toBeNull();
  });

  it("setPin(null) clears the pin", () => {
    setPin("demo", undefined, "app", "pin.1");
    setPin("demo", undefined, "app", null);
    expect(getPin("demo", undefined, "app")).toBeNull();
    expect(readPins()).toEqual({});
  });

  it("remote peer keys are distinct from local", () => {
    setPin("web", "http://p1:8080", "api", "pin.remote");
    setPin("web", undefined, "api", "pin.local");
    expect(getPin("web", "http://p1:8080", "api")).toBe("pin.remote");
    expect(getPin("web", undefined, "api")).toBe("pin.local");
    expect(Object.keys(listPins())).toHaveLength(2);
  });

  it("corrupt storage is ignored, not a crash", () => {
    window.localStorage.setItem("ferriage:console-pins", "not json");
    expect(readPins()).toEqual({});
    expect(getPin("demo", undefined, "app")).toBeNull();
  });
});
