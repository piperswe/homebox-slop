"""Compare public build manifests only. Never read live configuration or catalogs."""

import json
import sys
from pathlib import Path


def entries(path):
    data = json.loads(Path(path).read_text())
    # Normalize only the retired v1 file-handle fields. Keep comparing all
    # operations, protocols, and other fields across the v2 transition.
    if data.get("version") == 1:
        for row in data["providers"] + data["protocols"]:
            if not row.get("ready"):
                continue
            fields = row["fields"]
            for field in fields:
                if field["key"] == "endpoint" and field["label"] == "Approved endpoint":
                    field["label"] = "API base URL"
                if field["key"] == "source" and field.get("choices") == ["secret", "handle"]:
                    field["choices"] = ["secret", "keyless"] if row.get("supportsCustomEndpoints") else ["secret"]
            row["fields"] = [f for f in fields if f["key"] != "handle"]
    return {
        (kind, row["id"]): row
        for kind in ("providers", "protocols")
        for row in data[kind]
    }


def widened(before, after):
    """A field whose numeric range only grew still accepts every saved value."""
    if len(before) != len(after):
        return False
    for old, new in zip(before, after):
        rest = lambda f: {k: v for k, v in f.items() if k not in ("min", "max")}
        if rest(old) != rest(new):
            return False
        for bound, grew in (("min", lambda o, n: n <= o), ("max", lambda o, n: n >= o)):
            if old.get(bound) == new.get(bound):
                continue
            if bound not in old or bound not in new or not grew(old[bound], new[bound]):
                return False
    return True


def incompatible(before, after):
    if not before.get("ready"):
        return False
    return (
        not after.get("ready")
        or before["protocol"] != after["protocol"]
        or bool(set(before["operations"]) - set(after["operations"]))
        or not widened(before["fields"], after["fields"])
    )


def main(previous, candidate):
    old, new = entries(previous), entries(candidate)
    blocked = False
    print("## Provider compatibility")
    for kind, name in sorted(old.keys() | new.keys()):
        before, after = old.get((kind, name), {}), new.get((kind, name), {})
        if before == after:
            continue
        change = "added" if not before else "removed" if not after else "changed"
        impact = incompatible(before, after)
        blocked |= impact
        status = after.get("reason") or ("verified" if after else "absent")
        print(f"- {kind} `{name}` {change} ({status})")
        if impact:
            print("  - Existing connections may be affected. Preserve support or supply a migration before merging.")
    generic = [r["id"] for r in new.values() if r["ready"] and r["protocol"] == "openai"]
    print("\nGeneric API-key form coverage — " + ", ".join(sorted(set(generic))))
    disabled = sorted({r["id"] for r in new.values() if not r["ready"]})
    print("\nDisabled pending authentication or transport verification — " + ", ".join(disabled))
    return int(blocked)


if __name__ == "__main__":
    sys.exit(main(*sys.argv[1:]))
