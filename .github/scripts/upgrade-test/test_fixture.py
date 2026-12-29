from contextlib import contextmanager
from email import policy
from email.parser import BytesParser
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
from tempfile import TemporaryDirectory
from threading import Thread
import unittest
from unittest.mock import Mock
from fixture import API, seed, verify


@contextmanager
def fixture_server(handle):
    class Handler(BaseHTTPRequestHandler):
        def respond(self):
            payload = self.rfile.read(int(self.headers.get("Content-Length", "0")))
            status, body = handle(self.command, self.path, self.headers, payload)
            self.send_response(status)
            self.end_headers()
            if body is not None:
                self.wfile.write(body if isinstance(body, bytes) else json.dumps(body).encode())

        do_GET = do_POST = respond

        def log_message(self, *_args):
            pass

    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        thread = Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01}, daemon=True)
        thread.start()
        try:
            yield API(f"http://127.0.0.1:{server.server_port}")
        finally:
            server.shutdown()
            thread.join()


class FixtureAPITests(unittest.TestCase):
    def setUp(self):
        self.api = API("http://localhost:7745")
        self.api.call = Mock(return_value={"id": "record"})

    def test_entity_payload_uses_current_api_and_parent(self):
        self.api.create("token", {"location": "loc", "item": "thing"}, "item", "Laptop", "parent")
        self.api.call.assert_called_once_with("POST", "/entities", token="token", body={
            "name": "Laptop", "description": "Upgrade fixture", "entityTypeId": "thing",
            "quantity": 1, "tagIds": [], "parentId": "parent",
        })

    def test_legacy_source_uses_old_routes_only_for_missing_types(self):
        self.api.call.return_value = None
        self.assertIsNone(self.api.types("token"))
        self.api.call.assert_called_once_with("GET", "/entity-types", token="token", missing=True)
        self.api.call.reset_mock()
        self.api.call.return_value = {"id": "legacy"}
        self.api.create("token", None, "item", "Laptop", "parent")
        self.api.call.assert_called_once_with("POST", "/items", token="token", body={
            "name": "Laptop", "description": "Upgrade fixture", "locationId": "parent", "quantity": 1,
        })

    def test_register_uses_invitation_and_logs_in_after_no_content(self):
        self.api.call.side_effect = [None, {"token": "session"}]
        self.assertEqual(self.api.register("test@example.invalid", "Test", "invite"), "session")
        self.assertEqual(self.api.call.call_args_list[0].kwargs["body"]["token"], "invite")
        self.assertEqual(self.api.call.call_args_list[1].args, ("POST", "/users/login"))

    def test_transport_decodes_json_and_redacts_failed_requests(self):
        def response(method, path, headers, payload):
            if path == "/api/v1/value":
                return 200, {"valid": True}
            if path == "/api/v1/empty":
                return 204, None
            if path == "/api/v1/not-found":
                return 404, {"body": "sensitive"}
            return 400, {"body": "sensitive"}

        with fixture_server(response) as api:
            self.assertEqual(api.call("GET", "/value"), {"valid": True})
            self.assertIsNone(api.call("POST", "/empty", body={}))
            self.assertIsNone(api.call("GET", "/not-found", missing=True))
            with self.assertRaises(RuntimeError) as error:
                api.call("POST", "/failure?token=secret", token="secret", body={"password": "secret"})
            self.assertEqual(str(error.exception), "POST /failure returned 400")

    def test_legacy_seed_is_verified_through_unified_routes(self):
        users, records, downloads = {}, {}, {}
        upgrade = False

        def response(method, path, headers, payload):
            kind, *parts = path.removeprefix("/api/v1/").split("/")
            identity = headers.get("Authorization", "").removeprefix("Bearer ")
            group = users.get(identity)
            content_type = headers.get("Content-Type", "")
            data = json.loads(payload) if content_type == "application/json" else {}
            if method == "POST":
                if kind == "users" and parts == ["register"]:
                    users[data["email"]] = data["token"] or f"group-{len(set(users.values())) + 1}"
                    return 204, None
                if kind == "users" and parts == ["login"]:
                    return (200, {"token": data["username"]}) if data["username"] in users else (401, None)
                if kind == "groups" and parts == ["invitations"]:
                    return 201, {"token": group}
                if kind == "items" and len(parts) == 2 and parts[1] == "attachments":
                    message = BytesParser(policy=policy.default).parsebytes(
                        f"Content-Type: {content_type}\r\n\r\n".encode() + payload
                    )
                    file = next(field for field in message.iter_parts() if field.get_filename())
                    record = records[(group, parts[0])]
                    attachment = f"attachment-{parts[0]}"
                    record["attachments"] = [{"id": attachment, "title": None, "name": file.get_filename()}]
                    downloads[(group, parts[0], attachment)] = file.get_payload(decode=True)
                    return 201, None
                if kind in {"items", "locations", "tags"} or (kind, parts) == ("groups", ["notifiers"]):
                    identifier = f"record-{len(records)}"
                    data["id"] = identifier
                    data["kind"] = parts[0] if parts else kind
                    records[(group, identifier)] = data
                    return 201, data
            if kind == "groups":
                return 200, {"id": group}
            if kind == "entity-types" and upgrade:
                return 200, {"items": [{"id": "place", "isLocation": True}, {"id": "item", "isLocation": False}]}
            if kind == "notifiers" and upgrade:
                return 200, [value for (owner, _), value in records.items() if owner == group and value["kind"] == kind]
            if kind == "entities" and upgrade and len(parts) == 3:
                body = downloads.get((group, parts[0], parts[2]))
                return (200, body) if body is not None else (404, None)
            if kind == "tags" or (kind == "entities" and upgrade):
                value = records.get((group, parts[0]))
                return (200, value) if value else (404, None)
            return 404, None

        with TemporaryDirectory() as directory, fixture_server(response) as api:
            path = Path(directory) / "upgrade.json"
            seed(api, path)
            self.assertEqual(len(users), 7)
            upgrade = True
            verify(api, path)
            grandchild = next(value for (owner, _), value in records.items() if owner == "group-1" and value["kind"] == "items")
            foreign = api.login("upgrade-owner-2@homebox.test")
            self.assertIsNone(api.call("GET", f"/entities/{grandchild['id']}", token=foreign, missing=True))
            grandchild["locationId"] = "unknown"
            with self.assertRaisesRegex(AssertionError, "parent location lost"):
                verify(api, path)


if __name__ == "__main__":
    unittest.main()
