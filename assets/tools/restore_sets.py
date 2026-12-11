"""Finds the (class, hidden player bodygroups) combinations that need a restore model.

Reads tf/scripts/items/items_game.txt and the class models in tf/tf2_misc_dir.vpk from the
installed game and writes assets/src/restore_sets.json.

Usage: python -I restore_sets.py <tf dir> <output json>
"""

import collections
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import keyvalues  # noqa: E402
import studio  # noqa: E402
import vpk  # noqa: E402

CLASSES = ["scout", "soldier", "pyro", "demoman", "heavy", "engineer", "medic", "sniper", "spy"]
CLASS_MODEL = {c: "models/player/%s.mdl" % {"demoman": "demo"}.get(c, c) for c in CLASSES}
COSMETIC_SLOTS = ("head", "misc")


def merge(dst, src):
    """RecursiveInheritKeyValues: src wins, blocks merge."""
    for k, v in src.items():
        if isinstance(v, dict):
            cur = dst.get(k)
            dst[k] = merge(cur if isinstance(cur, dict) else {}, v)
        else:
            dst[k] = v
    return dst


def resolve(item, prefabs, depth=0):
    """MergeDefinitionPrefab: prefabs apply right to left, then the item itself."""
    if depth > 32:
        raise ValueError("prefab nesting too deep")
    out = {}
    for name in reversed(item.get("prefab", "").split()):
        prefab = prefabs.get(name)
        if not isinstance(prefab, dict):
            raise ValueError("unknown prefab %r" % name)
        merge(out, resolve(prefab, prefabs, depth + 1))
    return merge(out, item)


def hidden_sets(item):
    """Every distinct set of player bodygroups the item hides: item level, plus each style's additions.

    The game hides a bodygroup when its player_bodygroups value is 1 (CEconEntity::UpdateBodygroups);
    entries with 0 are placeholders that styles build on.
    """
    visuals = item.get("visuals")
    if not isinstance(visuals, dict):
        return []
    base = set()
    pb = visuals.get("player_bodygroups")
    if isinstance(pb, dict):
        for name, value in pb.items():
            if not isinstance(value, dict) and value.strip() == "1":
                base.add(name)
    sets = [base]
    styles = visuals.get("styles")
    if isinstance(styles, dict):
        for style in styles.values():
            if not isinstance(style, dict):
                continue
            extra = style.get("additional_hidden_bodygroups")
            if isinstance(extra, dict):
                sets.append(base | set(extra))
    out = []
    for s in sets:
        t = tuple(sorted(s))
        if t and t not in out:
            out.append(t)
    return out


def skin_indexes(item):
    """skin_red/skin_blu values from the item and its styles."""
    found = []
    visuals = item.get("visuals")
    blocks = [item]
    if isinstance(visuals, dict):
        blocks.append(visuals)
        styles = visuals.get("styles")
        if isinstance(styles, dict):
            blocks.extend(s for s in styles.values() if isinstance(s, dict))
    for b in blocks:
        for key in ("skin_red", "skin_blu"):
            if key in b and not isinstance(b[key], dict):
                found.append((key, int(b[key])))
    return found


def class_bodygroups(pak):
    """Per class: bodygroup name -> info about its default (submodel 0) part."""
    out = {}
    for cls in CLASSES:
        path = CLASS_MODEL[cls]
        mdl = studio.MDL(pak.get_file(path).read())
        groups = {}
        for index, bp in enumerate(mdl.bodyparts):
            if index == 0:
                continue  # the class body itself
            default = bp.models[0]
            groups[bp.name.lower()] = {
                "bodypart": index,
                "submodels": len(bp.models),
                "default_visible": default.nummeshes > 0 and default.numvertices > 0,
                "default_name": default.name,
            }
        out[cls] = {"model": path, "checksum": mdl.checksum, "bodygroups": groups}
    return out


def main():
    tf_dir, out_path = sys.argv[1], sys.argv[2]
    with open(os.path.join(tf_dir, "scripts", "items", "items_game.txt"), "rb") as f:
        ig = keyvalues.parse(f.read().decode("utf-8", "replace"))["items_game"]
    prefabs, items = ig["prefabs"], ig["items"]

    combos = collections.Counter()
    skins = collections.Counter()
    max_skin = 0
    max_skin_items = []
    for defindex, raw in items.items():
        if defindex == "default" or not isinstance(raw, dict):
            continue
        item = resolve(raw, prefabs)
        if item.get("item_slot") not in COSMETIC_SLOTS:
            continue
        for key, value in skin_indexes(item):
            skins[(key, value)] += 1
            if value > max_skin:
                max_skin, max_skin_items = value, []
            if value == max_skin:
                max_skin_items.append(defindex)
        used = item.get("used_by_classes")
        if not isinstance(used, dict):
            continue
        classes = [c.lower() for c, v in used.items() if not isinstance(v, dict) and v.strip() != "0"]
        for s in hidden_sets(item):
            for cls in classes:
                if cls not in CLASSES:
                    raise ValueError("item %s: unknown class %r" % (defindex, cls))
                combos[(cls, s)] += 1

    with vpk.open(os.path.join(tf_dir, "tf2_misc_dir.vpk")) as pak:
        models = class_bodygroups(pak)

    sets, skipped, unknown = [], [], collections.defaultdict(set)
    for (cls, groups), count in sorted(combos.items()):
        known = models[cls]["bodygroups"]
        parts = []
        missing = []
        blank = []
        for g in groups:
            info = known.get(g)
            if info is None:
                missing.append(g)
                unknown[cls].add(g)
            elif not info["default_visible"]:
                blank.append(g)
            else:
                parts.append(g)
        entry = {"class": cls, "bodygroups": list(groups), "items": count}
        if missing:
            entry["not_on_class_model"] = missing
        if blank:
            entry["blank_by_default"] = blank
        if parts:
            entry["parts"] = parts
            entry["model"] = "%s/%s" % (cls, "-".join(parts))
            sets.append(entry)
        else:
            entry["reason"] = "nothing visible to restore"
            skipped.append(entry)

    result = {
        "comment": "Generated by assets/tools/restore_sets.py from the installed items_game.txt and class models.",
        "max_skin_index": max_skin,
        "max_skin_index_items": sorted(set(max_skin_items), key=lambda s: (len(s), s)),
        "skin_families": max(2, max_skin + 1 + (max_skin + 1) % 2),
        "skin_index_counts": {"%s=%d" % k: v for k, v in sorted(skins.items())},
        "combos": len(combos),
        "classes": models,
        "unknown_bodygroups": {c: sorted(v) for c, v in sorted(unknown.items())},
        "sets": sets,
        "skipped": skipped,
    }
    with open(out_path, "w", encoding="utf-8", newline="\n") as f:
        json.dump(result, f, indent=1)
        f.write("\n")
    models_needed = sorted({e["model"] for e in sets})
    print("combos %d, with parts %d, skipped %d, distinct models %d, max skin %d (%s)" % (
        len(combos), len(sets), len(skipped), len(models_needed), max_skin, ", ".join(result["max_skin_index_items"][:10])))
    print("unknown bodygroups:", result["unknown_bodygroups"])


if __name__ == "__main__":
    main()
