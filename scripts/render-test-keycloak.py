"""Render disposable Keycloak fixtures; these credentials are never for deployment."""
import os
import json
import pathlib
import sys

source = pathlib.Path(__file__).resolve().parents[1] / "server/internal/starter/e2e/keycloak"
realm = json.loads((source / "realm.json").read_text())
realm["clients"] = json.loads((source / "clients.json").read_text())
port = os.environ.get("STARTER_E2E_WEB_PORT", "18080")
for client in realm["clients"]:
    client["redirectUris"] = [url.replace(":18080", ":" + port) for url in client.get("redirectUris", [])]
    client["webOrigins"] = [url.replace(":18080", ":" + port) for url in client.get("webOrigins", [])]
    attributes = client.get("attributes") or {}
    for key, value in list(attributes.items()):
        if isinstance(value, str):
            attributes[key] = value.replace(":18080", ":" + port)
    client["attributes"] = attributes
realm["users"] = json.loads((source / "users.json").read_text())
target = pathlib.Path(sys.argv[1])
target.mkdir(parents=True, exist_ok=True)
(target / "starter-test-realm.json").write_text(json.dumps(realm, indent=2) + "\n")
