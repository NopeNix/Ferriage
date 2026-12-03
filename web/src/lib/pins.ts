// Session 120, fix 3 (follow-up): a console pin's id is
// minted and held by the SPA. The BFF holds the upstream
// exec pipe; if the pin id were React state only, going
// back to the Stacks overview (StackDetail unmount) would
// lose it, and the re-opened panel would dial a fresh
// empty console instead of re-joining the pinned session
// (and getting its buffered output replayed). So the pin
// id is persisted per (stack, peer, service) in
// localStorage — the same origin that the BFF gates —
// so a fresh mount dials `pinProtocol(id)` again and the
// BFF joins the live pin. Unpinning ends the session by
// clearing the id; the BFF pin dies with its upstream.

const KEY = "ferriage:console-pins";

export type PinMap = Record<string, string>;

const keyFor = (stack: string, peer: string | undefined, svc: string) =>
  `${peer ?? "local"}::${stack}::${svc}`;

export function readPins(): PinMap {
  try {
    const raw = window.localStorage.getItem(KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    if (!parsed || typeof parsed !== "object") return {};
    const out: PinMap = {};
    for (const [k, v] of Object.entries(parsed as Record<string, unknown>)) {
      if (typeof v === "string" && v) out[k] = v;
    }
    return out;
  } catch {
    return {};
  }
}

export function getPin(stack: string, peer: string | undefined, svc: string): string | null {
  return readPins()[keyFor(stack, peer, svc)] ?? null;
}

export function setPin(stack: string, peer: string | undefined, svc: string, id: string | null): void {
  const map = readPins();
  const k = keyFor(stack, peer, svc);
  if (id) map[k] = id;
  else delete map[k];
  try {
    window.localStorage.setItem(KEY, JSON.stringify(map));
  } catch {
    /* storage full / private mode — pin won't survive reload */
  }
}

export function listPins(): PinMap {
  return readPins();
}
