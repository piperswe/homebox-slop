#!/usr/bin/env python3
"""Build and verify disposable Garage upgrade inputs from exact Git revisions."""

import argparse
from contextlib import closing, contextmanager
from hashlib import sha256
from http.client import HTTPConnection
import json
import os
from pathlib import Path
import shutil
import socket
import sqlite3
import subprocess
import tarfile
import tempfile
import time
from urllib.parse import urlencode
from uuid import uuid4
from zipfile import ZipFile


CHECKPOINTS = {
    "design": ("0e829c26d8da3a69a94ec6060738d9b7a89d453d", 20261230000001, 1),
    "pre-m0": ("a85df3d1212928efd460a32dcee5c3443c08a295", 20261230000001, 1),
    "m0": ("f88e61e952e3a8b893dc7c1ef38aa6cc7b1b3d8c", 20261231000004, 2),
    "m5": ("3e683869d0649936940f0b22a1fd5c091715fbb8", 20261231000010, 8),
}
ENGINES = ("sqlite3", "postgres")
POSTGRES_IMAGE = "postgres:17-alpine"
FIXTURE_PASSWORD = "Garage synthetic fixture password"
USERS = {
    "owner": "m13-owner@example.test",
    "other": "m13-other@example.test",
}
ITEM = {"name": "M13 fixture generator", "description": "Synthetic inventory", "quantity": 1}
WORK = {"name": "M13 fixture service", "completedDate": "2024-02-29", "cost": "18.25"}
FILE_NAME = "m13-fixture-receipt.txt"
FILE_CONTENT = b"Garage M13 synthetic receipt. No real inventory or personal information.\n"
MIGRATION_QUERY = "SELECT MAX(version_id) FROM goose_db_version WHERE is_applied"


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def require_equal(actual, expected, label):
    if actual != expected:
        raise RuntimeError(f"{label}: expected {expected!r}, got {actual!r}")


def wait_for(check):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        try:
            if check():
                return
        except (OSError, subprocess.CalledProcessError):
            pass
        time.sleep(0.25)
    raise RuntimeError("Fixture service did not start within 30 seconds")


def build(repo, root, revision):
    source = root / "source"
    source.mkdir()
    archive = root / "source.tar"
    run("git", "-C", repo, "archive", "--output", archive, revision, "backend")
    with tarfile.open(archive) as checkout:
        checkout.extractall(source, filter="data")
    binary = root / "homebox"
    run("go", "build", "-buildvcs=false", "-trimpath", "-o", binary, "./app/api", cwd=source / "backend")
    return binary


@contextmanager
def database(root, engine):
    if engine == "sqlite3":
        database_path = root / "homebox.db"
        yield {
            "DRIVER": "sqlite3",
            "SQLITE_PATH": (
                f"{database_path}?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite"
            ),
        }, None
        return

    password = uuid4().hex
    container = run(
        "docker", "run", "--rm", "--detach", "--pull=never",
        "--publish", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql/data",
        "--env", f"POSTGRES_PASSWORD={password}", "--env", "POSTGRES_DB=garage_fixture", POSTGRES_IMAGE,
        capture_output=True, text=True,
    ).stdout.strip()
    try:
        # TCP excludes the temporary bootstrap server, which has no TCP listener.
        wait_for(lambda: run(
            "docker", "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", "postgres", "-d", "garage_fixture",
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        ).returncode == 0)
        address = run("docker", "port", container, "5432/tcp", capture_output=True, text=True).stdout.strip()
        yield {
            "DRIVER": "postgres", "HOST": "127.0.0.1", "PORT": address.rsplit(":", 1)[1],
            "DATABASE": "garage_fixture", "USERNAME": "postgres", "PASSWORD": password, "SSL_MODE": "disable",
        }, container
    finally:
        run("docker", "stop", container, stdout=subprocess.DEVNULL)


def api(port, method, path, *, payload=None, body=None, token=None,
        content_type="application/json", expected=(200,)):
    conn = HTTPConnection("127.0.0.1", port, timeout=5)
    headers = {"Content-Type": content_type}
    if token:
        headers["Authorization"] = token if token.startswith("Bearer ") else f"Bearer {token}"
    try:
        data = json.dumps(payload) if payload is not None else body
        conn.request(method, f"/api/v1{path}", body=data, headers=headers)
        response = conn.getresponse()
        raw = response.read()
        if response.status not in expected:
            raise RuntimeError(f"{method} {path} returned {response.status}: {raw[:300]!r}")
        if raw and response.headers.get_content_type() == "application/json":
            return json.loads(raw)
        return raw
    finally:
        conn.close()


@contextmanager
def application(binary, root, settings):
    (root / "blobs").mkdir(exist_ok=True)
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    env = {
        "PATH": os.environ["PATH"],
        "HBOX_WEB_HOST": "127.0.0.1", "HBOX_WEB_PORT": str(port),
        "HBOX_STORAGE_CONN_STRING": (root / "blobs").as_uri(), "HBOX_STORAGE_PREFIX_PATH": "store",
        "HBOX_OPTIONS_ALLOW_REGISTRATION": "true", "HBOX_AUTH_RATE_LIMIT_ENABLED": "false",
        "HBOX_AUTH_API_KEY_PEPPER": "disposable-fixture-pepper-for-garage-m13",
        "HBOX_GARAGE_EMERGENCY_STOP": "true", "HBOX_SEARCH_DRIVER": "database",
        **{f"HBOX_DATABASE_{key}": value for key, value in settings.items()},
    }
    log_path = root / "homebox.log"
    with log_path.open("wb") as log:
        process = subprocess.Popen([binary], cwd=root, env=env, stdout=log, stderr=subprocess.STDOUT)
        try:
            def healthy():
                if process.poll() is not None:
                    raise RuntimeError(f"HomeBox exited with status {process.returncode}")
                return api(port, "GET", "/status")

            wait_for(healthy)
            yield port
        except (OSError, RuntimeError):
            print(log_path.read_text(errors="replace")[-4000:])
            raise
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()
                    raise RuntimeError("HomeBox did not shut down cleanly") from None


def login(port, role):
    session = api(port, "POST", "/users/login", payload={"username": USERS[role], "password": FIXTURE_PASSWORD})
    return session["token"]


def register_fixture_users(port):
    for role, email in USERS.items():
        api(port, "POST", "/users/register", expected=(204,), payload={
            "name": f"M13 fixture {role}", "email": email, "password": FIXTURE_PASSWORD,
        })


def upload(port, path, token, name, data, mime, fields, expected):
    boundary = uuid4().hex
    form = b"".join(
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"{key}\"\r\n\r\n{value}\r\n".encode()
        for key, value in fields.items()
    )
    form += (
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{name}\"\r\n"
        f"Content-Type: {mime}\r\n\r\n"
    ).encode() + data + f"\r\n--{boundary}--\r\n".encode()
    return api(port, "POST", path, token=token, body=form,
               content_type=f"multipart/form-data; boundary={boundary}", expected=(expected,))


def seed(port):
    register_fixture_users(port)
    token = login(port, "owner")
    item = api(port, "POST", "/entities", token=token, payload=ITEM, expected=(200, 201))
    path = f"/entities/{item['id']}"
    work = api(port, "POST", f"{path}/maintenance", token=token, payload=WORK, expected=(200, 201))
    updated = upload(port, f"{path}/attachments", token, FILE_NAME, FILE_CONTENT, "text/plain", {"name": FILE_NAME}, 201)
    require_equal(len(updated["attachments"]), 1, "attachment count")
    return {"item": item["id"], "work": work["id"], "attachment": updated["attachments"][0]["id"]}


def verify(port, ids):
    users = {}
    for role, email in USERS.items():
        user = api(port, "GET", "/users/self", token=login(port, role))["item"]
        require_equal(user["email"], email, "user email")
        require_equal(user["name"], f"M13 fixture {role}", "user name")
        users[role] = user["id"]
    if "users" in ids:
        require_equal(users, ids["users"], "user identities")
    token = login(port, "owner")
    path = f"/entities/{ids['item']}"
    item = api(port, "GET", path, token=token)
    require_equal({key: item[key] for key in ITEM}, ITEM, "inventory item")
    entries = api(port, "GET", f"{path}/maintenance", token=token)
    require_equal(len(entries), 1, "maintenance count")
    require_equal(entries[0]["id"], ids["work"], "maintenance identity")
    require_equal({key: str(entries[0][key]) for key in WORK}, WORK, "maintenance entry")
    attachment = api(port, "GET", f"{path}/attachments/{ids['attachment']}", token=token)
    require_equal(attachment, FILE_CONTENT, "attachment original")
    api(port, "GET", path, token=login(port, "other"), expected=(403, 404))
    return users


def wait_for_job(port, path, token):
    def completed():
        result = api(port, "GET", path, token=token)
        if result["status"] == "failed":
            raise RuntimeError(f"Collection job failed: {result['error']}")
        return result["status"] == "completed"

    wait_for(completed)


def export_collection(port, ids, out, version):
    token = login(port, "owner")
    job = api(port, "POST", "/group/exports", token=token, expected=(202,))
    path = f"/group/exports/{job['id']}"
    wait_for_job(port, path, token)
    data = api(port, "GET", f"{path}/download", token=token)
    out.write_bytes(data)
    with ZipFile(out) as archive:
        require_equal(archive.testzip(), None, "archive CRC")
        manifest = json.loads(archive.read("manifest.json"))
        require_equal(manifest["schemaVersion"], version, "archive schema version")
        require_equal(manifest["counts"]["maintenance_entries"], 1, "archived maintenance count")
        require_equal(archive.read(f"attachments/{ids['attachment']}"), FILE_CONTENT, "archived original")
    api(port, "DELETE", path, token=token, expected=(204,))
    return {"schema": version, "sha256": sha256(data).hexdigest()}


def checkpoint(root, out, container):
    if container is None:
        with closing(sqlite3.connect((root / "homebox.db").as_uri() + "?mode=ro", uri=True)) as source:
            with closing(sqlite3.connect(out / "homebox.db")) as target:
                source.backup(target)
    else:
        with (out / "postgres.dump").open("wb") as dump:
            run("docker", "exec", container, "pg_dump", "-U", "postgres", "-Fc", "garage_fixture", stdout=dump)
    shutil.copytree(root / "blobs", out / "blobs")


def migration(root, container):
    if container is None:
        with closing(sqlite3.connect((root / "homebox.db").as_uri() + "?mode=ro", uri=True)) as db:
            return db.execute(MIGRATION_QUERY).fetchone()[0]
    version = run(
        "docker", "exec", container, "psql", "-U", "postgres", "-d", "garage_fixture", "-Atc", MIGRATION_QUERY,
        capture_output=True, text=True,
    ).stdout
    return int(version.strip())


def verify_checkpoint(binary, fixture, manifest, expected_migration):
    with tempfile.TemporaryDirectory(prefix="m13-verify-") as scratch:
        root = Path(scratch)
        shutil.copytree(fixture / "blobs", root / "blobs")
        with database(root, manifest["engine"]) as (settings, container):
            if container is None:
                shutil.copyfile(fixture / "homebox.db", root / "homebox.db")
            else:
                with (fixture / "postgres.dump").open("rb") as dump:
                    run("docker", "exec", "-i", container, "pg_restore", "-U", "postgres", "-d", "garage_fixture",
                        "--exit-on-error", stdin=dump)
            with application(binary, root, settings) as port:
                verify(port, manifest["ids"])
            require_equal(migration(root, container), expected_migration, "restored migration version")


def verify_archive(binary, fixture, manifest, expected_migration):
    archive = (fixture / "collection.zip").read_bytes()
    require_equal(sha256(archive).hexdigest(), manifest["collectionArchive"]["sha256"], "archive checksum")
    with tempfile.TemporaryDirectory(prefix="m13-import-") as scratch:
        root = Path(scratch)
        with database(root, manifest["engine"]) as (settings, container):
            with application(binary, root, settings) as port:
                register_fixture_users(port)
                token = login(port, "owner")
                fields = {}
                if manifest["collectionArchive"]["schema"] == 1:
                    group = api(port, "GET", "/groups", token=token)
                    fields["confirmedCurrency"] = group["currency"]
                job = upload(port, "/group/import", token, "collection.zip", archive, "application/zip", fields, 202)
                wait_for_job(port, f"/group/exports/{job['id']}", token)
                items = api(port, "GET", "/entities?" + urlencode({"q": ITEM["name"]}), token=token)["items"]
                matches = [item for item in items if item["name"] == ITEM["name"]]
                require_equal(len(matches), 1, "imported item count")
                item_id = matches[0]["id"]
                path = f"/entities/{item_id}"
                item = api(port, "GET", path, token=token)
                entries = api(port, "GET", f"{path}/maintenance", token=token)
                require_equal(len(entries), 1, "imported maintenance count")
                require_equal(len(item["attachments"]), 1, "imported attachment count")
                ids = {"item": item_id, "work": entries[0]["id"], "attachment": item["attachments"][0]["id"]}
                for key, value in ids.items():
                    if value == manifest["ids"][key]:
                        raise RuntimeError(f"Archive retained the source ID for {key}")
                ids["users"] = verify(port, ids)
            with application(binary, root, settings) as port:
                verify(port, ids)
            require_equal(migration(root, container), expected_migration, "import destination migration version")


def prepare(args):
    out = Path(args.output).resolve()
    out.mkdir(mode=0o700)
    repo = Path(__file__).resolve().parents[3]
    for name in args.checkpoint or CHECKPOINTS:
        revision, version, archive_version = CHECKPOINTS[name]
        with tempfile.TemporaryDirectory(prefix=f"m13-{name}-") as scratch:
            build_root = Path(scratch)
            binary = build(repo, build_root, revision)
            for engine in args.engine or ENGINES:
                root = build_root / engine
                target = out / name / engine
                root.mkdir()
                target.mkdir(parents=True)
                with database(root, engine) as (settings, container):
                    with application(binary, root, settings) as port:
                        ids = seed(port)
                        ids["users"] = verify(port, ids)
                        archive = export_collection(port, ids, target / "collection.zip", archive_version)
                    require_equal(migration(root, container), version, "source migration version")
                    checkpoint(root, target, container)
                manifest = {
                    "revision": revision, "engine": engine, "migration": version, "ids": ids,
                    "collectionArchive": archive, "attachmentSha256": sha256(FILE_CONTENT).hexdigest(),
                }
                verify_checkpoint(binary, target, manifest, version)
                (target / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
                print(f"{name} {engine}: verified v{archive_version} archive and restored checkpoint at {version}", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    setup = commands.add_parser("prepare", help="build and verify historical fixtures in a new directory")
    setup.add_argument("output")
    setup.add_argument("--checkpoint", action="append", choices=CHECKPOINTS)
    setup.add_argument("--engine", action="append", choices=ENGINES)
    check = commands.add_parser("verify", help="verify a copy of one checkpoint with a supplied build")
    check.add_argument("fixture", type=Path)
    check.add_argument("binary", type=Path)
    check.add_argument("--migration", required=True, type=int)
    check.add_argument("--archive", action="store_true", help="import the logical ZIP into a fresh collection")
    args = parser.parse_args()
    if args.command == "prepare":
        prepare(args)
    else:
        fixture = args.fixture.resolve()
        manifest = json.loads((fixture / "manifest.json").read_text())
        verify_input = verify_archive if args.archive else verify_checkpoint
        verify_input(args.binary.resolve(), fixture, manifest, args.migration)
        kind = f"v{manifest['collectionArchive']['schema']} archive" if args.archive else "checkpoint"
        print(f"{manifest['engine']} {kind} from {manifest['revision']} verified at {args.migration}")


if __name__ == "__main__":
    main()
