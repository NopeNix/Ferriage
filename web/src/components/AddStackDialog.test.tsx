import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const saveComposeMock = vi.fn();
const deployMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    saveCompose: (...args: unknown[]) => saveComposeMock(...args),
    deploy: (...args: unknown[]) => deployMock(...args),
  },
}));

import { AddStackDialog, addStackHosts, validStackName } from "./AddStackDialog";

const MESH = {
  self: { peer_id: "self", stacks: [] },
  peers: [
    { url: "http://peer-b:8080", reachable: true, peer_id: "peer-b", hostname: "edge-01", stacks: [] },
    { url: "http://peer-c:8080", reachable: false, error: "dial tcp: connection refused" },
  ],
};

describe("addStackHosts", () => {
  it("lists self + every configured peer", () => {
    const hosts = addStackHosts(MESH);
    expect(hosts.map((h) => `${h.value}:${h.label}:${h.reachable}`)).toEqual([
      ":this peer:true",
      "http://peer-b:8080:edge-01:true",
      "http://peer-c:8080:http://peer-c:8080:false",
    ]);
  });
});

describe("validStackName", () => {
  it("accepts the peer's name charset", () => {
    expect(validStackName("watchtower")).toBe(true);
    expect(validStackName("my-stack_1.2")).toBe(true);
  });

  it("rejects empties, dots and separators", () => {
    expect(validStackName("")).toBe(false);
    expect(validStackName(".")).toBe(false);
    expect(validStackName("..")).toBe(false);
    expect(validStackName("a/b")).toBe(false);
    expect(validStackName("a b")).toBe(false);
    expect(validStackName("a:b")).toBe(false);
  });
});

describe("AddStackDialog", () => {
  beforeEach(() => {
    saveComposeMock.mockReset();
    saveComposeMock.mockResolvedValue({ name: "watchtower", file: "compose.yaml", content: "" });
    deployMock.mockReset();
    deployMock.mockResolvedValue({ stack: "watchtower", services: [], healthy: true });
  });

  it("creates on the selected hosts then deploys", async () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    // Default selection: self + reachable peer-b. Uncheck peer-b.
    fireEvent.click(screen.getByTestId("add-stack-host-http://peer-b:8080"));
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toBeInTheDocument());
    expect(saveComposeMock).toHaveBeenCalledTimes(1);
    expect(saveComposeMock).toHaveBeenCalledWith("watchtower", expect.stringContaining("services:"), undefined);
    expect(deployMock).toHaveBeenCalledTimes(1);
    expect(deployMock).toHaveBeenCalledWith("watchtower", undefined);
  });

  it("deploys on a remote host through its peer URL", async () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    // Default selection: self + peer-b. Uncheck self.
    fireEvent.click(screen.getByTestId("add-stack-host-self"));
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-http://peer-b:8080")).toBeInTheDocument());
    expect(saveComposeMock).toHaveBeenCalledWith("watchtower", expect.any(String), "http://peer-b:8080");
    expect(deployMock).toHaveBeenCalledWith("watchtower", "http://peer-b:8080");
  });

  it("don't-start creates but skips deploy", async () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    fireEvent.click(screen.getByTestId("add-stack-dont-start"));
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toBeInTheDocument());
    expect(saveComposeMock).toHaveBeenCalledTimes(2);
    expect(deployMock).not.toHaveBeenCalled();
    expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("created, not started");
  });

  it("reports a create failure per host and stays open", async () => {
    saveComposeMock.mockRejectedValueOnce(new Error("400 invalid compose: bad"));
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toBeInTheDocument());
    expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("failed");
    // The second host is still attempted.
    expect(saveComposeMock).toHaveBeenCalledTimes(2);
  });

  it("disables submit for an invalid name or no hosts", () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    expect(screen.getByTestId("add-stack-submit")).toBeDisabled();
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "a/b" } });
    expect(screen.getByTestId("add-stack-submit")).toBeDisabled();
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    expect(screen.getByTestId("add-stack-submit")).not.toBeDisabled();
    fireEvent.click(screen.getByTestId("add-stack-host-all"));
    expect(screen.getByTestId("add-stack-submit")).toBeDisabled();
  });

  it("disables offline hosts", () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    expect(screen.getByTestId("add-stack-host-http://peer-c:8080")).toBeDisabled();
  });
});
