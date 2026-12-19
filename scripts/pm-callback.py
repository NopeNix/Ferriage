#!/usr/bin/env python3
"""PM callback helper: enable a webhook on an OWUI automation and fire it.

Secrets handling: the API credential is read at runtime from a 600-perm
file, and the webhook credential is generated server-side (or supplied
to the update call), written only to the 600-perm hook file. Nothing
secret is ever printed.

Live-shape note: the deployed instance stores the webhook as a trigger
entry ``{"type": "webhook", "token": ..., "allow_get": false}`` inside
``data.triggers`` and the prompt/target/model under ``data.action``;
the list endpoint is ``GET /api/v1/automations/list``. The spec's
``data.webhook`` wording maps onto that trigger entry here.
"""
import argparse
import copy
import json
import os
import secrets
import sys
import urllib.error
import urllib.request
from datetime import datetime, timezone
from pathlib import Path

DEFAULT_BASE = "https://oi.nopenix.de"
DEFAULT_KEY_FILE = Path.home() / ".config" / "owui-phil-api-key"
HTTP_TIMEOUT = 15
FIRE_TIMEOUT = 10


class Failure(Exception):
    def __init__(self, message, code=1):
        super().__init__(message)
        self.code = code


def base_url():
    return os.environ.get("PM_CB_BASE", DEFAULT_BASE).rstrip("/")


def read_credential(path):
    try:
        value = Path(path).read_text(encoding="utf-8").strip()
    except OSError:
        raise Failure("error: cannot read credential file", 1)
    if not value:
        raise Failure("error: credential file is empty", 1)
    return value


def api_request(method, path, credential, payload=None, timeout=HTTP_TIMEOUT):
    endpoint = base_url() + path
    data = None
    headers = {
        "Authorization": "Bearer " + credential,
        "Accept": "application/json",
    }
    if payload is not None:
        data = json.dumps(payload).encode("utf-8")
        headers["Content-Type"] = "application/json"
    request = urllib.request.Request(endpoint, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            body = response.read().decode("utf-8", errors="replace")
            status = response.status
    except urllib.error.HTTPError as exc:
        raise Failure(f"error: request failed (http {exc.code})", 1)
    except (urllib.error.URLError, TimeoutError, OSError):
        raise Failure("error: request failed (network)", 1)
    if not body.strip():
        return status, {}
    try:
        return status, json.loads(body)
    except ValueError:
        raise Failure("error: invalid response", 1)


def webhook_trigger(data):
    """Return the webhook trigger entry from automation data, or None.

    Live shape: ``data.triggers`` is a list; the webhook is the entry
    with ``type == "webhook"``. The spec's flat ``data.webhook`` shape
    is accepted too, so either representation reads the same way.
    """
    if not isinstance(data, dict):
        return None
    flat = data.get("webhook")
    if isinstance(flat, dict) and flat.get("token"):
        return flat
    triggers = data.get("triggers")
    if isinstance(triggers, list):
        for entry in triggers:
            if isinstance(entry, dict) and entry.get("type") == "webhook":
                return entry
    return None


def action_of(data):
    if isinstance(data, dict) and isinstance(data.get("action"), dict):
        return data["action"]
    return data if isinstance(data, dict) else {}


def automation_view(item):
    if not isinstance(item, dict):
        return {"id": None, "name": None, "active": None,
                "webhook": False, "last_run_at": None}
    trigger = webhook_trigger(item.get("data") or {})
    return {
        "id": item.get("id"),
        "name": item.get("name"),
        "active": item.get("is_active", item.get("active")),
        "webhook": bool(trigger and trigger.get("token")),
        "last_run_at": item.get("last_run_at"),
    }


def default_hook_file(automation_id):
    short = str(automation_id)[:8]
    return Path.home() / ".config" / f"pm-cb-hook-{short}.txt"


def resolve_hook_file(explicit, automation_id=None):
    if explicit:
        return Path(explicit)
    if automation_id:
        return default_hook_file(automation_id)
    candidates = sorted((Path.home() / ".config").glob("pm-cb-hook-*.txt"))
    if len(candidates) != 1:
        raise Failure("error: specify --hook-file", 1)
    return candidates[0]


def write_hook_file(path, destination):
    parent = path.parent
    if str(parent):
        parent.mkdir(parents=True, exist_ok=True)
    fd = os.open(str(path), os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    try:
        os.fchmod(fd, 0o600)
        with os.fdopen(fd, "w", encoding="utf-8") as handle:
            handle.write(destination + "\n")
    except OSError:
        raise Failure("error: cannot write hook file", 1)
    return path


def target_chat_id(data):
    target = action_of(data).get("target")
    if isinstance(target, dict):
        chat = target.get("chat_id")
        if chat:
            return chat
    return ""


def cmd_setup(args):
    credential = read_credential(args.key_file)
    _, before = api_request(
        "GET", f"/api/v1/automations/{args.automation_id}", credential
    )
    if not isinstance(before, dict):
        raise Failure("error: invalid response", 1)
    data = before.get("data") or {}
    if not isinstance(data, dict):
        raise Failure("error: invalid response", 1)
    existing = webhook_trigger(data)
    if existing and existing.get("token") and not args.rotate:
        print("error: already configured", file=sys.stderr)
        return 2

    if args.rotate and existing:
        # Server-side rotation: the response carries the fresh credential;
        # it flows only from there into the hook file, never to stdout.
        _, rotated = api_request(
            "POST",
            f"/api/v1/automations/{args.automation_id}/token/regenerate",
            credential,
        )
        rotated_trigger = (
            webhook_trigger(rotated.get("data") or {})
            if isinstance(rotated, dict)
            else None
        )
        if not rotated_trigger or not rotated_trigger.get("token"):
            print("error: verification failed", file=sys.stderr)
            return 3
    else:
        new_data = copy.deepcopy(data)
        entry = {
            "type": "webhook",
            "token": secrets.token_urlsafe(32),
            "allow_get": False,
        }
        triggers = new_data.get("triggers")
        if isinstance(triggers, list):
            replaced = False
            for index, item in enumerate(triggers):
                if isinstance(item, dict) and item.get("type") == "webhook":
                    triggers[index] = entry
                    replaced = True
                    break
            if not replaced:
                triggers.append(entry)
        else:
            new_data["triggers"] = [entry]
        new_data.pop("webhook", None)
        form = {
            "name": before.get("name"),
            "folder_id": before.get("folder_id"),
            "data": new_data,
            "meta": before.get("meta", {}),
            "is_active": before.get("is_active", True),
        }
        api_request(
            "POST",
            f"/api/v1/automations/{args.automation_id}/update",
            credential,
            payload=form,
        )

    _, after = api_request(
        "GET", f"/api/v1/automations/{args.automation_id}", credential
    )
    if not isinstance(after, dict):
        raise Failure("error: verification failed", 3)
    after_data = after.get("data") or {}
    if not isinstance(after_data, dict):
        raise Failure("error: verification failed", 3)
    after_trigger = webhook_trigger(after_data)
    webhook_present = bool(after_trigger and after_trigger.get("token"))
    before_action = action_of(data)
    after_action = action_of(after_data)
    preserved = all(
        after_action.get(field) == before_action.get(field)
        for field in ("prompt", "target", "model_id")
    )
    if not webhook_present or not preserved:
        print("error: verification failed", file=sys.stderr)
        return 3

    destination = (
        f"{base_url()}/api/v1/automations/hooks/"
        f"{args.automation_id}/{after_trigger['token']}"
    )
    hook_path = write_hook_file(
        resolve_hook_file(args.hook_file, args.automation_id), destination
    )
    try:
        mode = oct(os.stat(str(hook_path)).st_mode & 0o777)
    except OSError:
        mode = "600"
    print(f"automation_id={args.automation_id}")
    print(f"chat_id={target_chat_id(after_data)}")
    print(f"hook_file={hook_path}")
    print(f"mode={mode}")
    print("webhook_on=true")
    return 0


def cmd_fire(args):
    hook_path = resolve_hook_file(args.hook_file)
    try:
        destination = hook_path.read_text(encoding="utf-8").strip()
    except OSError:
        raise Failure("error: cannot read hook file", 1)
    if not destination:
        raise Failure("error: hook file is empty", 1)
    fired_at = datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")
    payload = {
        "variables": {
            "conversation_id": args.conversation_id,
            "status": args.status,
            "fired_at": fired_at,
        }
    }
    headers = {"Content-Type": "application/json", "Accept": "application/json"}
    request = urllib.request.Request(
        destination,
        data=json.dumps(payload).encode("utf-8"),
        headers=headers,
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=FIRE_TIMEOUT) as response:
            status = response.status
            body = response.read().decode("utf-8", errors="replace").strip()
    except urllib.error.HTTPError as exc:
        raise Failure(f"error: request failed (http {exc.code})", 1)
    except (urllib.error.URLError, TimeoutError, OSError):
        raise Failure("error: request failed (network)", 1)
    print(f"http_status={status}")
    print(f"fired_at={fired_at}")
    print(f"response={body}")
    return 0


def cmd_status(args):
    credential = read_credential(args.key_file)
    if args.automation_id:
        _, item = api_request(
            "GET", f"/api/v1/automations/{args.automation_id}", credential
        )
        items = [item] if isinstance(item, dict) else []
    else:
        # Live list endpoint; the bare path serves the SPA shell, not JSON.
        _, payload = api_request("GET", "/api/v1/automations/list", credential)
        if isinstance(payload, list):
            items = payload
        elif isinstance(payload, dict):
            items = None
            for field in ("automations", "items", "data", "results"):
                candidate = payload.get(field)
                if isinstance(candidate, list):
                    items = candidate
                    break
            if items is None:
                items = [payload] if payload else []
        else:
            items = []
    for item in items:
        if isinstance(item, dict):
            print(json.dumps(automation_view(item)))
    return 0


def build_parser():
    parser = argparse.ArgumentParser(
        prog="pm-callback.py",
        description=(
            "Enable and fire the PM callback webhook on an OWUI automation. "
            "Secrets are never printed."
        ),
    )
    parser.add_argument(
        "--key-file",
        default=str(DEFAULT_KEY_FILE),
        help="path to the API credential file",
    )
    subparsers = parser.add_subparsers(dest="command", required=True)

    def add_key_option(sub):
        sub.add_argument(
            "--key-file",
            default=None,
            help="path to the API credential file",
        )

    setup_parser = subparsers.add_parser(
        "setup", help="enable the webhook on one automation"
    )
    setup_parser.add_argument("automation_id")
    setup_parser.add_argument("--hook-file", default=None)
    setup_parser.add_argument("--rotate", action="store_true")
    add_key_option(setup_parser)
    setup_parser.set_defaults(func=cmd_setup)

    fire_parser = subparsers.add_parser(
        "fire", help="fire the callback for a finished worker"
    )
    fire_parser.add_argument("conversation_id")
    fire_parser.add_argument("status")
    fire_parser.add_argument("--hook-file", default=None)
    add_key_option(fire_parser)
    fire_parser.set_defaults(func=cmd_fire)

    status_parser = subparsers.add_parser(
        "status", help="print safe automation fields (no secrets)"
    )
    status_parser.add_argument("automation_id", nargs="?", default=None)
    add_key_option(status_parser)
    status_parser.set_defaults(func=cmd_status)
    return parser


def main(argv=None):
    parser = build_parser()
    args = parser.parse_args(argv)
    # Per-subcommand --key-file (after the subcommand) wins over the global one.
    sub_key = getattr(args, "key_file", None)
    # argparse stores the subcommand option in the same dest, so a value
    # given after the subcommand already replaced the global default when
    # present, and holds None (its own default) otherwise via set_defaults
    # handling below: fall back to the documented default then.
    if sub_key is None:
        args.key_file = str(DEFAULT_KEY_FILE)
    try:
        return args.func(args)
    except Failure as exc:
        print(str(exc), file=sys.stderr)
        return exc.code


if __name__ == "__main__":
    sys.exit(main())
