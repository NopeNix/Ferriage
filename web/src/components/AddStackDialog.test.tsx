import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const saveComposeMock = vi.fn();
const deployMock = vi.fn();
const removeStackMock = vi.fn();
const backupSettingsMock = vi.fn();
const saveBackupSettingsMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    saveCompose: (...args: unknown[]) => saveComposeMock(...args),
    deploy: (...args: unknown[]) => deployMock(...args),
    removeStack: (...args: unknown[]) => removeStackMock(...args),
    backupSettings: (...args: unknown[]) => backupSettingsMock(...args),
    saveBackupSettings: (...args: unknown[]) => saveBackupSettingsMock(...args),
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
    window.localStorage.clear();
    saveComposeMock.mockReset();
    saveComposeMock.mockResolvedValue({ name: "watchtower", file: "compose.yaml", content: "" });
    deployMock.mockReset();
    deployMock.mockResolvedValue({ stack: "watchtower", services: [], healthy: true });
    removeStackMock.mockReset();
    removeStackMock.mockResolvedValue({ service: "watchtower", action: "remove", ok: true });
    backupSettingsMock.mockReset();
    backupSettingsMock.mockResolvedValue({ stack: "watchtower", retention_keep: 0, schedule: { enabled: false, kind: "daily", time: "", interval_hours: 0 }, scope: { mode: "stack", services: [], include_volumes: true, stop_during_backup: false, selection_mode: "all", files: [], volumes: [], future_files: "include", future_volumes: "include" }, destination: "", effective_keep: 7, password_set: true, services_known: ["web"] });
    saveBackupSettingsMock.mockReset();
    saveBackupSettingsMock.mockResolvedValue({});
  });

  // Session 105 #8: nothing is preselected — tests tick the
  // hosts they want explicitly.
  const tickSelf = () => fireEvent.click(screen.getByTestId("add-stack-host-self"));
  const tickPeerB = () => fireEvent.click(screen.getByTestId("add-stack-host-http://peer-b:8080"));

  it("creates on the selected hosts then deploys", async () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    tickSelf();
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toBeInTheDocument());
    expect(saveComposeMock).toHaveBeenCalledTimes(1);
    expect(saveComposeMock).toHaveBeenCalledWith("watchtower", expect.stringContaining("services:"), undefined, false);
    expect(deployMock).toHaveBeenCalledTimes(1);
    expect(deployMock).toHaveBeenCalledWith("watchtower", undefined);
  });

  it("deploys on a remote host through its peer URL", async () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    tickPeerB();
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-http://peer-b:8080")).toBeInTheDocument());
    expect(saveComposeMock).toHaveBeenCalledWith("watchtower", expect.any(String), "http://peer-b:8080", false);
    expect(deployMock).toHaveBeenCalledWith("watchtower", "http://peer-b:8080");
  });

  it("don't-start creates but skips deploy", async () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    tickSelf();
    tickPeerB();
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
    tickSelf();
    tickPeerB();
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toBeInTheDocument());
    expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("failed");
    // The second host is still attempted.
    expect(saveComposeMock).toHaveBeenCalledTimes(2);
  });

  it("549 default predeploy writes nothing (no settings GET/POST)", async () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    expect(screen.getByTestId("add-stack-predeploy-compose-only")).toBeChecked();
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    tickSelf();
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("created + deployed"));
    expect(backupSettingsMock).not.toHaveBeenCalled();
    expect(saveBackupSettingsMock).not.toHaveBeenCalled();
  });

  it("549 nondefault predeploy: GET+patch+POST per host after deploy", async () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    tickSelf();
    fireEvent.click(screen.getByTestId("add-stack-predeploy-full"));
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("created + deployed"));
    expect(backupSettingsMock).toHaveBeenCalledWith("watchtower", undefined);
    expect(saveBackupSettingsMock).toHaveBeenCalledTimes(1);
    const [nm, req] = saveBackupSettingsMock.mock.calls[0];
    expect(nm).toBe("watchtower");
    expect(req.scope.predeploy_backup).toBe("full");
    expect(req.scope.future_files).toBe("include");
  });

  it("549 predeploy write failure never fails creation (detail line)", async () => {
    saveBackupSettingsMock.mockRejectedValue(new Error("boom-settings"));
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    tickSelf();
    fireEvent.click(screen.getByTestId("add-stack-predeploy-none"));
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("couldn't save the backup setting: boom-settings"));
    expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("ok");
  });

  it("disables submit for an invalid name or no hosts", () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    expect(screen.getByTestId("add-stack-submit")).toBeDisabled();
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "a/b" } });
    expect(screen.getByTestId("add-stack-submit")).toBeDisabled();
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    // Still no hosts ticked — submit stays disabled.
    expect(screen.getByTestId("add-stack-submit")).toBeDisabled();
    tickSelf();
    expect(screen.getByTestId("add-stack-submit")).not.toBeDisabled();
    // host-all toggles to "all reachable" (still enabled),
    // clicking again clears to none (disabled).
    fireEvent.click(screen.getByTestId("add-stack-host-all"));
    expect(screen.getByTestId("add-stack-submit")).not.toBeDisabled();
    fireEvent.click(screen.getByTestId("add-stack-host-all"));
    expect(screen.getByTestId("add-stack-submit")).toBeDisabled();
  });

  it("disables offline hosts", () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    expect(screen.getByTestId("add-stack-host-http://peer-c:8080")).toBeDisabled();
  });

  // Session 105 #8: standing defaults. "Set as default" on
  // hover persists the host; a default host is badged and
  // shows "Unset default" on hover; both keep working for
  // any number of hosts.
  it("sets and unsets standing default hosts", async () => {
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    const btn = screen.getByTestId("add-stack-default-self");
    expect(btn).toHaveTextContent("Set as default");
    fireEvent.click(btn);
    expect(screen.getByTestId("add-stack-default-badge-self")).toBeInTheDocument();
    expect(screen.getByTestId("add-stack-default-self")).toHaveTextContent("Unset default");
    // Setting a default also ticks the host for this dialog.
    expect(screen.getByTestId("add-stack-host-self")).toBeChecked();
    // Many defaults allowed.
    fireEvent.click(screen.getByTestId("add-stack-default-http://peer-b:8080"));
    expect(screen.getByTestId("add-stack-default-badge-http://peer-b:8080")).toBeInTheDocument();
    // Unset removes it.
    fireEvent.click(screen.getByTestId("add-stack-default-self"));
    expect(screen.queryByTestId("add-stack-default-badge-self")).toBeNull();
    expect(window.localStorage.getItem("ferriage:add-stack:default-hosts")).toContain("http://peer-b:8080");
    expect(window.localStorage.getItem("ferriage:add-stack:default-hosts")).not.toContain('""');
  });

  // A 409 from one host must not stop the rollout to the
  // others; the conflict row offers skip / overwrite /
  // purge+recreate for that host only.
  it("surfaces 409 per host and resolves with skip, others still created", async () => {
    saveComposeMock.mockRejectedValueOnce(new Error('409 stack "watchtower" already exists (set overwrite to replace its compose file)'));
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    tickSelf();
    tickPeerB();
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toBeInTheDocument());
    // Self conflicted, peer-b still created.
    expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("failed");
    expect(screen.getByTestId("add-stack-result-http://peer-b:8080")).toHaveTextContent("ok");
    expect(saveComposeMock).toHaveBeenCalledTimes(2);
    // Skip resolves the conflict row without another write.
    fireEvent.click(screen.getByTestId("add-stack-skip-self"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("skipped"));
    expect(saveComposeMock).toHaveBeenCalledTimes(2);
  });

  it("overwrite retries with the flag for that host only", async () => {
    saveComposeMock
      .mockRejectedValueOnce(new Error('409 stack "watchtower" already exists'))
      .mockResolvedValueOnce({ name: "watchtower", file: "compose.yaml", content: "" })
      .mockResolvedValueOnce({ name: "watchtower", file: "compose.yaml", content: "" });
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    tickSelf();
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-overwrite-self")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("add-stack-overwrite-self"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("created + deployed"));
    // Only self was ticked: 1 initial (409) + 1 overwrite.
    expect(saveComposeMock).toHaveBeenNthCalledWith(2, "watchtower", expect.any(String), undefined, true);
  });

  it("purge removes the existing stack then recreates it", async () => {
    saveComposeMock
      .mockRejectedValueOnce(new Error('409 stack "watchtower" already exists'))
      .mockResolvedValueOnce({ name: "watchtower", file: "compose.yaml", content: "" })
      .mockResolvedValueOnce({ name: "watchtower", file: "compose.yaml", content: "" });
    render(<AddStackDialog open mesh={MESH} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    tickSelf();
    fireEvent.click(screen.getByTestId("add-stack-submit"));
    await waitFor(() => expect(screen.getByTestId("add-stack-purge-self")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("add-stack-purge-self"));
    // 430: purge now routes through the shared destructive-confirm modal;
    // the acknowledge checkbox gates its button.
    await waitFor(() => expect(screen.getByTestId("add-stack-purge-confirm")).toBeInTheDocument());
    expect(screen.getByTestId("add-stack-purge-confirm-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("add-stack-purge-acknowledge"));
    fireEvent.click(screen.getByTestId("add-stack-purge-confirm-btn"));
    await waitFor(() => expect(screen.getByTestId("add-stack-result-self")).toHaveTextContent("created + deployed"));
    expect(removeStackMock).toHaveBeenCalledTimes(1);
    expect(removeStackMock).toHaveBeenCalledWith("watchtower", false, undefined);
  });

  it("pre-warns on hosts that already list the name", () => {
    const meshWithDb = {
      self: {
        peer_id: "self",
        stacks: [{ name: "watchtower", origin: "state", services: [], running_count: 0, container_count: 0 }],
      },
      peers: MESH.peers,
    };
    render(<AddStackDialog open mesh={meshWithDb} onClose={() => {}} />);
    fireEvent.change(screen.getByTestId("add-stack-name"), { target: { value: "watchtower" } });
    expect(screen.getByTestId("add-stack-exists-self")).toBeInTheDocument();
  });
});
