"""Seed and verify disposable Homebox upgrade fixtures through version-aware APIs."""

import argparse
import json
import os
from pathlib import Path
import uuid
from urllib.error import HTTPError
from urllib.request import Request, urlopen

PASSWORD = "UpgradeFixturePassword123!"


class API:
    def __init__(self, root):
        self.root = root.rstrip("/") + "/api/v1"

    def call(self, method, route, *, token=None, body=None, files=None, missing=False, raw=False):
        headers = {"Accept": "application/json"}
        if token:
            headers["Authorization"] = token if token.lower().startswith("bearer ") else "Bearer " + token
        data = None
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        if files is not None:
            boundary = "homebox-upgrade-" + uuid.uuid4().hex
            headers["Content-Type"] = "multipart/form-data; boundary=" + boundary
            chunks = []
            for key, value in files.items():
                chunks.append(("--" + boundary + '\r\nContent-Disposition: form-data; name="' + key + '"').encode())
                if isinstance(value, tuple):
                    filename, contents = value
                    chunks += [('; filename="' + filename + '"\r\nContent-Type: text/plain\r\n\r\n').encode(), contents, b"\r\n"]
                else:
                    chunks += [b"\r\n\r\n", str(value).encode(), b"\r\n"]
            data = b"".join(chunks) + ("--" + boundary + "--\r\n").encode()
        try:
            with urlopen(Request(self.root + route, data=data, headers=headers, method=method), timeout=30) as response:
                payload = response.read()
                return payload if raw else json.loads(payload) if payload else None
        except HTTPError as exc:
            exc.close()
            if missing and exc.code == 404:
                return None
            # Do not dump tokens, passwords or response bodies to CI logs.
            raise RuntimeError(f"{method} {route.split('?')[0]} returned {exc.code}") from None

    def login(self, email):
        return self.call("POST", "/users/login", body={"username": email, "password": PASSWORD})["token"]

    def register(self, email, name, invite=""):
        self.call("POST", "/users/register", body={
            "email": email, "name": name, "password": PASSWORD, "token": invite,
        })
        return self.login(email)

    def types(self, token):
        result = self.call("GET", "/entity-types", token=token, missing=True)
        if result is None:
            return None
        if isinstance(result, dict):
            result = result["items"]
        return {
            "location": next(x["id"] for x in result if x["isLocation"]),
            "item": next(x["id"] for x in result if not x["isLocation"]),
        }

    def create(self, token, types, kind, name, parent=None):
        body = {"name": name, "description": "Upgrade fixture"}
        if types:
            body.update(entityTypeId=types[kind], quantity=1, tagIds=[])
            if parent:
                body["parentId"] = parent
            route = "/entities"
        else:
            route = "/locations" if kind == "location" else "/items"
            if parent:
                body["locationId"] = parent
            if kind == "item":
                body["quantity"] = 1
        return self.call("POST", route, token=token, body=body)["id"]


def seed(api, path):
    fixture = {"groups": []}
    for number, count in [(1, 5), (2, 2)]:
        owner_email = f"upgrade-owner-{number}@homebox.test"
        token = api.register(owner_email, f"Upgrade Owner {number}")
        group_id = api.call("GET", "/groups", token=token)["id"]
        group = {"id": group_id, "users": [owner_email], "entities": [], "tags": [], "notifiers": []}
        invite = api.call("POST", "/groups/invitations", token=token, body={"uses": count - 1})["token"]
        for member in range(1, count):
            email = f"upgrade-member-{number}-{member}@homebox.test"
            member_token = api.register(email, f"Upgrade Member {number}-{member}", invite)
            assert api.call("GET", "/groups", token=member_token)["id"] == group_id
            group["users"].append(email)
        types = api.types(token)
        locations = ["Living Room", "Garage"] if number == 1 else ["Home Office"]
        items = ["Laptop Computer", "Power Drill", "TV Remote", "Tool Box", "Coffee Maker"] if number == 1 else ["Monitor", "Keyboard"]
        location_ids = []
        for name in locations:
            entity_id = api.create(token, types, "location", name)
            group["entities"].append({"id": entity_id, "name": name, "kind": "location"})
            location_ids.append(entity_id)
        tags = ["Electronics", "Important"] if number == 1 else ["Work Equipment"]
        for name in tags:
            tag_id = api.call("POST", "/tags", token=token, body={"name": name, "description": "Upgrade fixture"})["id"]
            group["tags"].append({"id": tag_id, "name": name})
        if number == 1:
            notifier_route = "/notifiers" if types else "/groups/notifiers"
            notifier = api.call("POST", notifier_route, token=token, body={
                "name": "TESTING", "url": "generic+https://example.com/webhook", "isActive": False,
            })
            group["notifiers"].append({"id": notifier["id"], "name": "TESTING"})
        for index, name in enumerate(items):
            parent = location_ids[index % len(location_ids)]
            entity_id = api.create(token, types, "item", name, parent)
            attachment_name = f"upgrade-{number}-{index}.txt"
            contents = f"upgrade test attachment {number}/{index}"
            route = f"/{'entities' if types else 'items'}/{entity_id}/attachments"
            api.call("POST", route, token=token, files={
                "file": (attachment_name, contents.encode()), "type": "attachment", "name": attachment_name,
            })
            group["entities"].append({"id": entity_id, "name": name, "kind": "item", "parent": parent,
                                      "attachment": attachment_name, "contents": contents})
        fixture["groups"].append(group)
    path.write_text(json.dumps(fixture, indent=2) + "\n")
    print("Seeded two groups, seven accounts and inventory fixtures.")


def verify(api, path):
    fixture = json.loads(path.read_text())
    assert len(fixture["groups"]) == 2
    for group in fixture["groups"]:
        for email in group["users"]:
            token = api.login(email)
            assert api.call("GET", "/groups", token=token)["id"] == group["id"], f"wrong group for {email}"
        token = api.login(group["users"][0])
        types = api.types(token)
        assert types, "candidate image must expose current unified entity API"
        for tag in group["tags"]:
            result = api.call("GET", f"/tags/{tag['id']}", token=token)
            assert result["name"] == tag["name"]
        notifiers = api.call("GET", "/notifiers", token=token)
        for notifier in group["notifiers"]:
            assert any(n["id"] == notifier["id"] and n["name"] == notifier["name"] for n in notifiers)
        for entity in group["entities"]:
            result = api.call("GET", f"/entities/{entity['id']}", token=token)
            assert result["name"] == entity["name"], f"missing {entity['name']}"
            if entity["kind"] == "item":
                parent = result.get("parent") or {}
                location = result.get("location") or {}
                assert entity["parent"] in {result.get("parentId"), result.get("locationId"), parent.get("id"), location.get("id")}, "parent location lost"
                attachment = next(a for a in result["attachments"] if (a.get("title") or a.get("name")) == entity["attachment"])
                actual = api.call("GET", f"/entities/{entity['id']}/attachments/{attachment['id']}", token=token, raw=True)
                assert actual == entity["contents"].encode(), "attachment bytes lost"
    print("Verified all accounts, group membership, entities, tags, notifiers and attachment bytes.")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("mode", choices=["seed", "verify"])
    parser.add_argument("--url", default=os.environ.get("HOMEBOX_URL", "http://localhost:7745"))
    parser.add_argument("--fixture", type=Path, default=Path(os.environ.get("TEST_DATA_FILE", "/tmp/test-users.json")))
    args = parser.parse_args()
    (seed if args.mode == "seed" else verify)(API(args.url), args.fixture)


if __name__ == "__main__":
    main()
