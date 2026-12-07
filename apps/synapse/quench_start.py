"""Writes Synapse's config from the environment, then runs the homeserver.

Secrets not given in the environment are generated once into the data directory; the signing key and the
media store live there too. YAML files in /etc/synapse/conf.d are loaded after the generated config.
"""
import json
import os
import secrets
import sys

DATA = os.environ.get("SYNAPSE_DATA_DIR", "/var/lib/synapse")
CONF = "/tmp/homeserver.yaml"
CONFD = "/etc/synapse/conf.d"
PY = "/usr/src/synapse/venv/bin/python"

name = os.environ.get("SYNAPSE_SERVER_NAME")
if not name:
    sys.exit("SYNAPSE_SERVER_NAME is required (the domain in user IDs, @alice:<name>; it cannot change later)")


def secret(env):
    """The environment's value, else one generated once into DATA/secrets.json."""
    if os.environ.get(env):
        return os.environ[env]
    path = os.path.join(DATA, "secrets.json")
    known = json.load(open(path)) if os.path.exists(path) else {}
    if env not in known:
        known[env] = secrets.token_urlsafe(48)
        tmp = path + ".tmp"
        with os.fdopen(os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as f:
            json.dump(known, f)
        os.replace(tmp, path)
    return known[env]


def truthy(env):
    return os.environ.get(env, "").lower() in ("1", "true", "yes")


os.makedirs(os.path.join(DATA, "media_store"), exist_ok=True)

if os.environ.get("SYNAPSE_DB_HOST"):
    database = {"name": "psycopg2", "args": {
        "host": os.environ["SYNAPSE_DB_HOST"],
        "port": int(os.environ.get("SYNAPSE_DB_PORT", "5432")),
        "user": os.environ.get("SYNAPSE_DB_USER", "synapse"),
        "password": os.environ.get("SYNAPSE_DB_PASSWORD", ""),
        "dbname": os.environ.get("SYNAPSE_DB_NAME", "synapse"),
        "cp_min": 5, "cp_max": 10,
    }}
    if truthy("SYNAPSE_DB_ALLOW_UNSAFE_LOCALE"):
        database["allow_unsafe_locale"] = True
else:
    database = {"name": "sqlite3", "args": {"database": os.path.join(DATA, "homeserver.db")}}

listeners = [{
    "port": int(os.environ.get("SYNAPSE_HTTP_PORT", "8008")), "bind_addresses": ["0.0.0.0"],
    "type": "http", "tls": False, "x_forwarded": truthy("SYNAPSE_X_FORWARDED"),
    "resources": [{"names": ["client", "federation"], "compress": False}],
}]
if truthy("SYNAPSE_METRICS"):
    listeners.append({"port": int(os.environ.get("SYNAPSE_METRICS_PORT", "19090")),
                      "bind_addresses": ["0.0.0.0"], "type": "metrics"})

config = {
    "server_name": name,
    "public_baseurl": os.environ.get("SYNAPSE_PUBLIC_BASEURL") or f"https://{name}/",
    "pid_file": "/tmp/homeserver.pid",
    "listeners": listeners,
    "database": database,
    "media_store_path": os.path.join(DATA, "media_store"),
    "signing_key_path": os.path.join(DATA, f"{name}.signing.key"),
    "registration_shared_secret": secret("SYNAPSE_REGISTRATION_SHARED_SECRET"),
    "macaroon_secret_key": secret("SYNAPSE_MACAROON_SECRET_KEY"),
    "form_secret": secret("SYNAPSE_FORM_SECRET"),
    "enable_registration": truthy("SYNAPSE_ENABLE_REGISTRATION"),
    "report_stats": truthy("SYNAPSE_REPORT_STATS"),
    "enable_metrics": truthy("SYNAPSE_METRICS"),
    "trusted_key_servers": [{"server_name": "matrix.org"}],
}
# JSON is YAML; the file holds secrets, so only the owner reads it
with os.fdopen(os.open(CONF, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as f:
    json.dump(config, f, indent=2)

args = [PY, "-m", "synapse.app.homeserver", "-c", CONF]
if os.path.isdir(CONFD):
    args += ["-c", CONFD]
if not os.path.exists(config["signing_key_path"]):
    import subprocess
    subprocess.run(args + ["--generate-keys"], check=True)
os.execv(PY, args + sys.argv[1:])
