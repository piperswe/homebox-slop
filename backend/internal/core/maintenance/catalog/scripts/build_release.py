#!/usr/bin/env python3
"""Project reviewed, individually scoped facts from the frozen local handoffs."""

import argparse
from collections import Counter, defaultdict
import csv
import gzip
import hashlib
import json
from pathlib import Path
import re
from urllib.parse import urlsplit

CATALOG = Path(__file__).resolve().parents[1]
VERSION = "2026-12-26.1"
MANIFEST_R1 = "ad5cedbbcab06ea0f4259fb6cf2a916744f10181eb17a7d261a6a73da0fd1af8"
MANIFEST_R2 = "bb4e330cfedaa1a907dee36a008b2a382bca9ed8ee6fe7d28ec39c8135517970"
AUDIT_HASH = "9699f25e73f4fa2e12dadecd054f08baceba84bd4e9abdb06d3b5995a760af49"

# Project scope decisions cover individually verified service facts and citations.
# They do not grant access to download, republish or reshape third-party documents.
ADDITIONS = {
    "Genesis Motor America": "owners.genesis.com",
    "Hyundai Motor America": "ownersmanual.hyundai.com",
    "Mercedes-Benz USA": "www.mbusa.com",
    "SRAM / RockShox": "www.sram.com",
    "Shimano": "si.shimano.com",
    "Tesla Motors": "service.tesla.com",
    "Triumph Motorcycles Limited": "api.triumphtechnicalinformation.com",
    "Velotric": "velotric.zendesk.com",
}
CORROBORATIONS = {
    "BMW Motorrad": "manuals.bmw-motorrad.com",
    "Cannondale": "www.cannondale.com",
    "KTM": "d2inxtzgf08fgn.cloudfront.net",
    "Porsche Cars North America": "files.porsche.com",
    "Triumph Motorcycles America Limited": "api.triumphtechnicalinformation.com",
    "Volvo Car USA": "azure-eu-assets.contentstack.com",
}
QUALIFIED_OPERATIONS = {
    "drivetrain.inspect", "engine_air_filter.clean", "frame_pivot_bearing.service",
    "pivot_axle.service", "shock_link.service",
}


def sha(data):
    return hashlib.sha256(data).hexdigest()


def checked(path, digest):
    raw = path.read_bytes()
    if sha(raw) != digest:
        raise ValueError(f"frozen input changed: {path.name}")
    return raw


def canonical(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def load(root, audit):
    m1 = json.loads(checked(root / "handoff-manifest.json", MANIFEST_R1))
    m2 = json.loads(checked(root / "r2/handoff-manifest.json", MANIFEST_R2))
    if any(m["production_rule_count"] != 0 or m["publication_state"] != "research_only" for m in (m1, m2)):
        raise ValueError("expected frozen research-only inputs")
    raw = gzip.decompress(checked(root / m1["candidate"]["path"], m1["candidate"]["gzip_sha256"]))
    if sha(raw) != m1["candidate"]["json_sha256"] or sha(raw) != m2["r1_candidate_json_sha256"]:
        raise ValueError("uncompressed r1 differs from the pinned archive")
    for item in m1["supplements"]:
        checked(root / item["path"], item["sha256"])
    artifacts = {item["path"]: checked(root / "r2" / item["path"], item["sha256"]) for item in m2["artifacts"]}
    for path, digest in m2["working_inputs_sha256"].items():
        checked(root / "r2" / path, digest)
    if m2["r1_handoff_manifest_sha256"] != MANIFEST_R1:
        raise ValueError("r2 does not refer to the expected r1 handoff")
    reviews = csv.DictReader(checked(audit, AUDIT_HASH).decode().splitlines(), delimiter="\t")
    return json.loads(raw), json.loads(artifacts["research-supplement.json"]), json.loads(gzip.decompress(artifacts["epa-2024-carline-identities.json.gz"])), {row["id"]: row for row in reviews}


def choices(row):
    """Translate exact review selectors. Unhandled configurations cannot ship."""
    publisher = row["publisher"]
    selectors = row["selectors"]
    conditions = row["conditions"]
    profile, confirm, notes = {}, {}, []
    duty, component = "", None
    if publisher == "BMW of North America":
        profile = {"trim": "base", "powertrain": "gasoline", "drivetrain": "RWD", "propulsion": "combustion"}
        confirm = {"transmission": "manual"}
    elif publisher == "Honda":
        profile = {"propulsion": "combustion"}
        confirm = {"engine": f'{selectors["engine_cc"]} cc', "modelCode": selectors["model_code"]}
        duty = "normal"
        notes = ["Poor roads, high speeds and repeated rapid acceleration can require earlier chain inspection. Confirm those conditions are absent before using this interval."]
    elif publisher in ("Hyundai Motor America", "Genesis Motor America"):
        if conditions != ["OEM normal use."]:
            return []
        profile, confirm, duty = {"powertrain": selectors["powertrain"], "propulsion": "combustion"}, {"engine": selectors["engine"]}, "normal"
        if selectors.get("manual_project"):
            profile["generation"] = selectors["manual_project"]
    elif publisher == "Mercedes-Benz USA":
        return [({"trim": trim}, {}, "", None, []) for trim in selectors["variant"].split(", ")]
    elif publisher == "Tesla Motors":
        if selectors != {"manual_variant": "2008 Roadster original owner’s manual", "powertrain": "battery_electric"}:
            return []
        profile = {"propulsion": "electric"}
    elif publisher == "Velotric":
        if row["normalized_operation_id"] != "drivetrain.inspect":
            return []
        expected = ["Use the U.S. manual for the exact model.", "The recommended schedule describes normal use. Follow the manual for earlier service as use increases."]
        if conditions != expected or selectors["trim"] != row["model"]:
            return []
        profile, duty = {"propulsion": "electric_assist"}, "normal"
        notes = ["This inspection interval applies to normal use. Review the cited manual for conditions that call for earlier work."]
    elif publisher == "SRAM / RockShox":
        if not selectors["installed_component_confirmed"] or len(conditions) != 1:
            return []
        profile, confirm = {"trim": selectors["trim"], "generation": str(row["generation"])}, {"configuration": selectors["interface"]}
        component = {"make": "RockShox", "model": selectors["component_code"], "assembly": "suspension_fork", "positions": ["front"]}
        notes = ["Use verified riding hours for the currently installed fork. Confirm its model and configuration from the serial-number lookup."]
    elif publisher == "Shimano":
        # The second check cites an unversioned page and the alternative link
        # points to an older caliper manual. Hold until the locator is reconciled.
        return []
    elif publisher.startswith("Triumph") or publisher == "BMW Motorrad":
        if selectors.get("handbook_market") != "US" or conditions:
            return []
        confirm = {"modelCode": selectors["model_code"]}
        if publisher.startswith("Triumph") and row["basis"] == "initial":
            notes = ["This rule covers the first service. Recurring service intervals are outside this rule."]
    elif publisher == "KTM":
        if conditions:
            return []
        profile, confirm = {"trim": selectors["trim"], "propulsion": "combustion"}, {"modelCode": selectors["model_code"]}
        if row["normalized_operation_id"] in ("rear_shock.service", "suspension_fork.service"):
            return []  # No verified current assembly model in the rule's evidence.
    elif publisher == "Porsche Cars North America":
        profile = {"trim": selectors["trim"], "propulsion": "combustion"}
        if "chassis_generation" in selectors:
            powertrain = selectors["fuel_or_powertrain"]
            profile.update(generation=selectors["chassis_generation"], powertrain=powertrain, propulsion="hybrid" if powertrain == "plug-in hybrid" else "combustion")
        else:
            profile.update(drivetrain=selectors["drivetrain"], powertrain=selectors["fuel"])
            confirm = {"engine": selectors["engine_displacement"], "transmission": selectors["transmission"]}
        if conditions == ["Dusty operation can require earlier filter replacement. The checklist does not publish a separate threshold."]:
            duty = "normal"
            notes = ["Use this interval in normal conditions. Frequent dusty operation can require earlier filter service."]
        elif conditions:
            return []
        if row["normalized_operation_id"] == "transmission_fluid.replace":
            notes = ["The cited service also calls for a transmission filter. Record the filter operation separately from this fluid exchange."]
    elif publisher == "Volvo Car USA":
        variant = selectors["variant"]
        if variant == "Recharge Pure Electric" and not conditions:
            return []  # Hold the normalized inspection until the source moisture-test effect is reviewed.
        elif variant == "ICE/PHEV/MHEV":
            if conditions == ["Mountain driving or humid climate."]:
                confirm = {"usageConditions": "mountain driving or humid climate"}
            elif conditions:
                return []
            profile = {}
        else:
            return []
    elif publisher == "Cannondale":
        riding = {("Dry riding conditions.",): "dry", ("Wet, muddy or sandy riding conditions.",): "wet, muddy or sandy"}
        if tuple(conditions) not in riding:
            return []
        profile = {"trim": selectors["trim"]}
        confirm = {"buildCode": selectors["factory_build_code"], "framePlatform": selectors["frame_platform"], "ridingConditions": riding[tuple(conditions)]}
        notes = ["Record actual riding hours for the confirmed frame and linkage. Recheck the interval when riding conditions change."]
    else:
        return []
    return [(profile, confirm, duty, component, notes)]


def limit(row):
    if row["logic"] not in ("single", "any") or not row["triggers"]:
        raise ValueError("unsupported trigger logic")
    out = {"variant": "initial" if row["basis"] == "initial" else "subsequent"}
    for trigger in row["triggers"]:
        metric, units = trigger["metric"], trigger["values"]
        values = [{"amount": str(units[unit]), "unit": unit} for unit in sorted(units, key=lambda unit: (unit != "mi", unit))]
        if metric == "calendar" and len(values) == 1 and set(units) <= {"day", "week", "month", "year"} and "calendar" not in out:
            out["calendar"] = values
        elif metric in ("distance", "usage") and "usage" not in out and set(units) <= ({"mi", "km"} if metric == "distance" else {"h", "min"}):
            out.update(dimension="distance" if metric == "distance" else "duration", usage=values)
        else:
            raise ValueError("unsupported or duplicate trigger")
    return out


def source(row):
    review = row.get("secondary_review") or row
    result = dict(publisher=row["publisher"], document=row["source_title"], url=row["source_url"], edition=row["source_edition"],
                locator=row["locator"], evidence=row["evidence"], fingerprint=row["original_evidence_sha256"],
                reviewedOn=review["reviewed_on"], reviewedBy=review["reviewer"])
    related = related_sources(row)
    if related:
        result["related"] = related
    return result


def related_sources(row):
    fitment = row.get("fitment_evidence")
    build = row.get("build_evidence")
    if row["publisher"] == "SRAM / RockShox" and fitment:
        return [
            dict(publisher="Santa Cruz Bicycles", document="5010 5 MY24 build specifications", url=fitment["source_url"], locator=fitment["locator"]),
            dict(publisher="SRAM / RockShox", document="Fork model information", url=fitment["component_identity_url"], locator=fitment["component_identity_locator"]),
        ]
    if row["publisher"] == "Velotric" and build:
        return [dict(publisher="Velotric", document="Model year and model name", url=build["model_year_source_url"], locator=build["model_year_locator"])]
    if row["publisher"] == "Cannondale" and build:
        return [dict(publisher="Cannondale", document="2023 North America dealerbook", url=build["source_url"], locator=build["locator"])]
    return []


# Match the runtime catalog's strings.Fields + strings.ToLower semantics.
# Python split treats four additional C0 control characters as whitespace;
# Python lower on a whole string also applies contextual Greek casing and
# expands capital dotted I. Go uses Unicode White_Space and simple rune lower.
GO_FIELDS = re.compile(r"[^\t\n\v\f\r \x85\xa0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+")


def normalized_label(value):
    return " ".join("".join("i" if char == "İ" else char.lower() for char in field)
                    for field in GO_FIELDS.findall(value))


def market_key(value):
    key = normalized_label(value)
    return "us" if key in ("u.s.", "usa", "united states") else key


def comparable_scope(row):
    # Kind and operation keys are exact identifiers; only human-facing identity
    # and market labels use runtime normalization.
    return (row["kind"], normalized_label(row["make"]), normalized_label(row["model"]),
            market_key(row["market"]), row.get("normalized_operation_id"))


def selectors_equal(left, right):
    if isinstance(left, str) and isinstance(right, str):
        return normalized_label(left) == normalized_label(right)
    # Frozen selectors also contain numbers and booleans; do not stringify or
    # otherwise change the comparison of those structural values.
    return left == right


def scope_overlap(left, right):
    if not set(left["years"]).intersection(right["years"]):
        return False
    other = right["selectors"]
    return all(key not in other or selectors_equal(value, other[key]) for key, value in left["selectors"].items())



def r1_fixtures(r1):
    for fixture in r1["preview_fixtures"][:2]:
        for rule_id in fixture["rule_ids"]:
            rule = r1["rules"][rule_id]
            doc = r1["sources"][rule["source_id"]]
            review = r1["source_reviews"][rule_id]
            if review["fingerprint"] != rule["fingerprint"]:
                raise ValueError(f"r1 review fingerprint mismatch: {rule_id}")
            yield dict(id=rule_id, r1_rule_id=rule_id, evidence=f"r1:{rule_id}", publisher=doc["publisher"], source_title=doc["title"],
                       source_url=review["url"], source_edition=doc["edition"], locator=review["locator"], reviewed_on=review["review_date"], reviewer=review["reviewer"],
                       original_evidence_sha256=rule["fingerprint"], normalized_operation_id=rule["operation_id"], kind=fixture["kind"], make=fixture["make"],
                       model=fixture["model"], market=fixture["market"], years=[fixture["selector"]["year"]], selectors=fixture["selector"], conditions=rule["conditions"],
                       basis=rule["basis"], logic=rule["logic"], triggers=rule["triggers"], group=rule["group"], state="r1_checked")


def build(r1, r2, epa, audit):
    operations = {r["key"]: r for r in json.loads((CATALOG.parents[1] / "garage/operations.json").read_bytes())["operations"]}
    blocked = set(r2["blocked_original_rule_ids"])
    if len(blocked) != 98 or blocked - r1["rules"].keys():
        raise ValueError("unexpected frozen exclusion list")
    holds = defaultdict(set)
    initial_holds = defaultdict(list)
    for row in r2["records"]:
        if row["state"].startswith("held") and row.get("r1_rule_id"):
            holds[row["r1_rule_id"]].update(row["years"])
        if row["state"].startswith("held") and row["basis"] == "initial":
            initial_holds[comparable_scope(row)].append(row)
    buckets = defaultdict(list)
    dispositions = {}
    for row in list(r1_fixtures(r1)) + [dict(r, evidence=f'r2:{r["id"]}') for r in r2["records"]]:
        state, row_id = row["state"], row["id"]
        scope = ADDITIONS if state == "independently_reverified_addition" else CORROBORATIONS if state == "independently_corroborated_r1" else {}
        if row.get("r1_rule_id") in blocked:
            dispositions[row_id] = "excluded original"
            continue
        if state.startswith("held"):
            dispositions[row_id] = "frozen applicability or disagreement hold"
            continue
        if state != "r1_checked" and urlsplit(row["source_url"]).hostname != scope.get(row["publisher"]):
            dispositions[row_id] = "outside authorized source scope"
            continue
        checked_row = audit.get(row_id, {})
        engine = operations.get(row["normalized_operation_id"])
        reviewed = checked_row.get("verdict") == "OK" or (checked_row.get("verdict") in {"QUAL", "HOLD"} and row["normalized_operation_id"] in QUALIFIED_OPERATIONS and checked_row.get("reason") == "op-not-in-M4")
        if not reviewed or checked_row.get("fingerprint") != row["original_evidence_sha256"]:
            dispositions[row_id] = "independent review hold"
            continue
        if not engine or engine["effect"] == "expense_recorded" or row["basis"] not in ("initial", "rolling") or not row["years"] or row["market"] != "US":
            dispositions[row_id] = "trigger, identity or operation cannot be represented"
            continue
        if holds[row.get("r1_rule_id")].intersection(row["years"]) or (row["basis"] == "rolling" and any(
            scope_overlap(row, held) for held in initial_holds[comparable_scope(row)]
        )):
            dispositions[row_id] = "overlapping applicability hold"
            continue
        if not all(row.get(field) for field in ("source_title", "source_edition", "locator")):
            dispositions[row_id] = "incomplete source citation"
            continue
        try:
            applicable, original = choices(row), limit(row)
        except (KeyError, ValueError):
            applicable = []
        if not applicable:
            dispositions[row_id] = "unresolved selector or trigger"
            continue
        dispositions[row_id] = "projected"
        for profile, confirm, duty, component, notes in applicable:
            applies = dict(kind=row["kind"], make=row["make"], model=row["model"], market=row["market"], years=sorted(row["years"]))
            if row["publisher"] == "Volvo Car USA":
                applies["powertrains"] = [
                    {"propulsion": "combustion", "label": "internal combustion"},
                    {"propulsion": "hybrid", "label": "plug-in hybrid"},
                    {"propulsion": "hybrid", "label": "mild hybrid"},
                ]
            for field, value in (("profile", profile), ("confirm", confirm), ("duty", duty), ("component", component)):
                if value:
                    applies[field] = value
            buckets[(canonical(applies), engine["key"])].append((row, engine, applies, notes, original))
    rules = []
    for entries in buckets.values():
        row, engine, applies, notes, _ = entries[0]
        phases = defaultdict(list)
        for _, _, _, _, original in entries:
            phases[original["variant"]].append(original)
        if any(any(value != choices[0] for value in choices) for choices in phases.values()):
            for row, *_ in entries:
                dispositions[row["id"]] = "conflicting thresholds in the same scope"
            continue
        mode = "rolling" if "subsequent" in phases else "once"
        limits = [phase[0] for phase in phases.values()]
        if mode == "once":
            limits[0] = dict(limits[0], variant="subsequent")
        sources = sorted({canonical(source(row)): source(row) for row, *_ in entries}.values(), key=lambda s: s["evidence"])
        key_scope = {k: v for k, v in applies.items() if k != "years"}
        stem = re.sub(r"[^a-z0-9]+", "-", (row["make"]+"-"+row["model"]).lower()).strip("-")
        key = f"homebox.{stem}.{min(applies['years'])}.{engine['key']}.{sha(canonical(key_scope).encode())[:10]}"
        rule = dict(key=key, revision=1, operation=engine["key"], operationRevision=1, effect=engine["effect"], mode=mode,
                    applies=applies, limits=sorted(limits, key=lambda l: l["variant"]), sources=sources)
        if notes:
            rule["notes"] = notes
        if row.get("group"):
            rule["group"] = row["group"]
        elif row["publisher"] == "Genesis Motor America" and engine["key"] == "engine_oil.replace":
            rule.update(group="oil-and-filter", partialGroup=True)
        elif engine["key"] in ("engine_oil.replace", "engine_oil_filter.replace"):
            rule["group"] = "oil-and-filter"
        rules.append(rule)
    identities = {}
    for year, make, model in epa["observations"]:
        if re.search(r"[a-zA-Z]", make) and 0 < len(make) <= 100 and 0 < len(model) <= 160:
            identity = dict(kind="automobile", make=make, model=model, market="US", year=year, basis="regulator", sourceUrl=epa["documentation_url"])
            identities[("automobile", make.casefold(), model.casefold(), year)] = identity
    for rule in rules:
        a = rule["applies"]
        for year in a["years"]:
            key = (a["kind"], a["make"].casefold(), a["model"].casefold(), year)
            if key in identities:
                continue
            identities[key] = dict(kind=a["kind"], make=a["make"], model=a["model"], market=a["market"], year=year,
                                   basis="manufacturer", sourceUrl=identity_url(rule["sources"][0]))
    bundle = dict(schema=1, version=VERSION, namespace="homebox", rules=sorted(rules, key=lambda r: r["key"]),
                  identities=sorted(identities.values(), key=canonical))
    return bundle, dispositions


def identity_url(citation):
    return citation.get("related", [citation])[0]["url"]


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("frozen_root", type=Path)
    cli.add_argument("independent_audit", type=Path)
    cli.add_argument("--output", type=Path, default=CATALOG / "release.json")
    cli.add_argument("--audit-output", type=Path, required=True, help="Private per-record dispositions")
    cli.add_argument("--check", action="store_true", help="Verify that the existing output exactly matches the projection")
    args = cli.parse_args()
    bundle, dispositions = build(*load(args.frozen_root, args.independent_audit))
    output = canonical(bundle) + "\n"
    if args.check:
        if args.output.read_text(encoding="utf-8") != output:
            raise SystemExit("published catalog differs from deterministic projection")
    else:
        args.output.write_text(output, encoding="utf-8", newline="\n")
    args.audit_output.write_text(
        json.dumps(dispositions, sort_keys=True, indent=2) + "\n", encoding="utf-8", newline="\n",
    )
    print("Catalog SHA-256", sha(output.encode()))
    print("Rules by vehicle kind", dict(Counter(rule["applies"]["kind"] for rule in bundle["rules"])))
    print("Private evidence dispositions", dict(Counter(dispositions.values())))


if __name__ == "__main__":
    main()
