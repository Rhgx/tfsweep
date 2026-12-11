"""Compiles the stub and restore QC sources with TF2's studiomdl and copies the results into assets/compiled.

studiomdl runs with -game pointing at a scratch mod folder that holds a minimal gameinfo.txt, so all
output lands in the scratch folder. The game install is only read (its VPKs are mounted read-only
so studiomdl can see the materials). After the build the script checks that nothing in the game
install was modified.

Usage: python -I build.py <tf dir> <assets dir> <scratch dir> [qc filter substring]
"""

import json
import os
import shutil
import struct
import subprocess
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import compare  # noqa: E402
import studio  # noqa: E402
import vpk  # noqa: E402

# The stub model every hidden cosmetic path gets (src/stub/<STUB>.qc).
STUB = "degenerate"
OUTPUT_EXTS = [".mdl", ".vvd", ".dx90.vtx", ".phy"]
UNUSED_EXTS = [".dx80.vtx", ".sw.vtx"]

# Hardware limits studiomdl writes into every .dx90.vtx header (vertCacheSize, maxBonesPerStrip,
# maxBonesPerTri, maxBonesPerVert); copied from its output for an empty model.
VTX_LIMITS = (24, 53, 9, 3)


def empty_vvd(checksum):
    """Header-only .vvd: version 4, one LOD, no vertices, no fixups."""
    return struct.pack("<4si i i 8i 4i", b"IDSV", 4, checksum, 1, *([0] * 8), 0, 64, 64, 64)


def empty_vtx(checksum):
    """Header-only .dx90.vtx: version 7, one LOD, zero body parts, an empty material replacement list."""
    header_size = 36
    return struct.pack("<i i H H i i i i i i", 7, VTX_LIMITS[0], VTX_LIMITS[1], VTX_LIMITS[2], VTX_LIMITS[3],
                       checksum, 1, header_size, 0, header_size) + struct.pack("<ii", 0, 0)


def zero_runtime_pointers(path):
    """Clears the pointer fields studiomdl leaks into the .mdl (texture material pointers, model and
    mesh vertex data pointers). The game overwrites or ignores them (stock models carry the same
    leftovers); zeroing them makes rebuilds byte-for-byte reproducible."""
    with open(path, "rb") as f:
        data = bytearray(f.read())
    mdl = studio.MDL(bytes(data))
    numtextures, textureindex = struct.unpack_from("<2i", data, 204)
    for i in range(numtextures):
        struct.pack_into("<2I", data, textureindex + i * studio.MDL_TEXTURE_SIZE + 16, 0, 0)
    bodypartindex = struct.unpack_from("<i", data, 236)[0]
    for b, bp in enumerate(mdl.bodyparts):
        bpoff = bodypartindex + b * studio.MDL_BODYPART_SIZE
        for m, model in enumerate(bp.models):
            moff = bpoff + bp.modelindex + m * studio.MDL_MODEL_SIZE
            struct.pack_into("<2I", data, moff + 108, 0, 0)
            for k in range(model.nummeshes):
                struct.pack_into("<I", data, moff + model.meshindex + k * studio.MDL_MESH_SIZE + 48, 0)
    with open(path, "wb") as f:
        f.write(data)


def add_missing_hardware_files(out_base):
    """studiomdl writes no .vvd/.dx90.vtx for a model without body parts; write empty ones."""
    with open(out_base + ".mdl", "rb") as f:
        mdl = studio.MDL(f.read())
    if mdl.bodyparts or os.path.exists(out_base + ".vvd") or os.path.exists(out_base + ".dx90.vtx"):
        return False
    with open(out_base + ".vvd", "wb") as f:
        f.write(empty_vvd(mdl.checksum))
    with open(out_base + ".dx90.vtx", "wb") as f:
        f.write(empty_vtx(mdl.checksum))
    return True

GAMEINFO = """"GameInfo"
{
	game	"tfsweep asset build"
	FileSystem
	{
		SteamAppId	440
		SearchPaths
		{
			mod+mod_write+default_write_path	|gameinfo_path|.
			game+game_write	|gameinfo_path|.
			game	"%(tf)s/tf2_misc.vpk"
			game	"%(tf)s/tf2_textures.vpk"
			game	"%(hl2)s/hl2_misc.vpk"
			game	"%(hl2)s/hl2_textures.vpk"
		}
	}
}
"""


def write_gameinfo(mod_dir, tf_dir):
    os.makedirs(mod_dir, exist_ok=True)
    root = os.path.dirname(tf_dir)
    text = GAMEINFO % {"tf": tf_dir.replace("\\", "/"), "hl2": os.path.join(root, "hl2").replace("\\", "/")}
    with open(os.path.join(mod_dir, "gameinfo.txt"), "w", encoding="ascii", newline="\r\n") as f:
        f.write(text)


def model_name(qc_path):
    with open(qc_path, encoding="ascii") as f:
        for line in f:
            parts = line.split()
            if parts and parts[0].lower() == "$modelname":
                return parts[1].strip('"')
    raise ValueError("%s: no $modelname" % qc_path)


def compile_qc(studiomdl, mod_dir, qc_path, log_path):
    name = model_name(qc_path)
    out_base = os.path.join(mod_dir, "models", name[:-len(".mdl")])
    for ext in OUTPUT_EXTS + UNUSED_EXTS:
        if os.path.exists(out_base + ext):
            os.remove(out_base + ext)
    cmd = [studiomdl, "-game", mod_dir, "-nop4", "-verbose", os.path.basename(qc_path)]
    proc = subprocess.run(cmd, cwd=os.path.dirname(qc_path), stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    log = proc.stdout.decode("latin1", "replace")
    os.makedirs(os.path.dirname(log_path), exist_ok=True)
    with open(log_path, "w", encoding="utf-8") as f:
        f.write(" ".join(cmd) + "\n\n" + log)
    errors = [line for line in log.splitlines() if line.lstrip().upper().startswith("ERROR")]
    if proc.returncode != 0 or errors or not os.path.exists(out_base + ".mdl"):
        raise RuntimeError("studiomdl failed for %s (exit %d), see %s:\n%s" % (
            qc_path, proc.returncode, log_path, "\n".join(errors[-10:] or log.splitlines()[-15:])))
    warnings = [line.strip() for line in log.splitlines() if "WARNING" in line.upper()]
    return out_base, warnings


def copy_outputs(out_base, dest_base):
    os.makedirs(os.path.dirname(dest_base), exist_ok=True)
    copied = []
    for ext in OUTPUT_EXTS:
        if os.path.exists(dest_base + ext):
            os.remove(dest_base + ext)
        if os.path.exists(out_base + ext):
            shutil.copyfile(out_base + ext, dest_base + ext)
            copied.append(ext)
    return copied


def verify(dest_base):
    """Header read plus checksum agreement across the copied files."""
    with open(dest_base + ".mdl", "rb") as f:
        mdl = studio.MDL(f.read())
    with open(dest_base + ".vvd", "rb") as f:
        vvd = studio.VVD(f.read())
    with open(dest_base + ".dx90.vtx", "rb") as f:
        vtx = studio.VTX(f.read())
    sums = {"mdl": mdl.checksum, "vvd": vvd.checksum, "vtx": vtx.checksum}
    if os.path.exists(dest_base + ".phy"):
        with open(dest_base + ".phy", "rb") as f:
            sums["phy"] = studio.phy_checksum(f.read())
    if len(set(sums.values())) != 1:
        raise RuntimeError("%s: checksum mismatch %s" % (dest_base, sums))
    if len(vtx.bodyparts) != len(mdl.bodyparts):
        raise RuntimeError("%s: vtx has %d body parts, mdl %d" % (dest_base, len(vtx.bodyparts), len(mdl.bodyparts)))
    return mdl, vvd, vtx, sums


def scan_install(game_root, since):
    """Files under the game install modified after `since` (should be none)."""
    changed = []
    for dirpath, _dirs, files in os.walk(game_root):
        for name in files:
            path = os.path.join(dirpath, name)
            try:
                if os.path.getmtime(path) >= since:
                    changed.append(path)
            except OSError:
                pass
    return changed


def main():
    tf_dir, assets_dir, scratch = [os.path.abspath(a) for a in sys.argv[1:4]]
    only = sys.argv[4] if len(sys.argv) > 4 else ""
    game_root = os.path.dirname(tf_dir)
    # The 32-bit studiomdl is used on purpose: the x64 build crashes (access violation in the
    # mesh optimizer) on the single zero-area triangle of the "degenerate" stub.
    studiomdl = os.path.join(game_root, "bin", "studiomdl.exe")
    if os.path.commonpath([scratch, game_root]) == game_root:
        raise ValueError("scratch dir must be outside the game install")
    mod_dir = os.path.join(scratch, "mod")
    log_dir = os.path.join(scratch, "logs")
    write_gameinfo(mod_dir, tf_dir)

    src = os.path.join(assets_dir, "src")
    out = os.path.join(assets_dir, "compiled")
    with open(os.path.join(src, "restore_sets.json"), encoding="utf-8") as f:
        sets = json.load(f)

    jobs = []  # (qc path, destination base without extension, restore model or None)
    jobs.append((os.path.join(src, "stub", STUB + ".qc"), os.path.join(out, "stub", STUB), None))
    for model in sorted({e["model"] for e in sets["sets"]}):
        cls, name = model.split("/")
        jobs.append((os.path.join(src, "restore", cls, name + ".qc"), os.path.join(out, "restore", cls, name), model))

    pak = vpk.open(os.path.join(tf_dir, "tf2_misc_dir.vpk"))
    class_models = {}

    def class_model(cls):
        if cls not in class_models:
            base = sets["classes"][cls]["model"][:-len(".mdl")]
            class_models[cls] = (studio.MDL(pak.get_file(base + ".mdl").read()),
                                 studio.VVD(pak.get_file(base + ".vvd").read()),
                                 studio.VTX(pak.get_file(base + ".dx90.vtx").read()))
        return class_models[cls]

    started = time.time() - 1
    report = []
    total = 0
    for qc, dest, restore in jobs:
        if only and only not in qc.replace("\\", "/"):
            continue
        rel = os.path.relpath(dest, out).replace("\\", "/")
        out_base, warnings = compile_qc(studiomdl, mod_dir, qc, os.path.join(log_dir, rel + ".log"))
        zero_runtime_pointers(out_base + ".mdl")
        if add_missing_hardware_files(out_base):
            warnings.append("no body parts: wrote header-only .vvd and .dx90.vtx")
        copied = copy_outputs(out_base, dest)
        mdl, vvd, vtx, sums = verify(dest)
        if restore:
            cls, name = restore.split("/")
            problems = compare.compare_restore((mdl, vvd, vtx), class_model(cls), name.split("-"), sets["skin_families"])
            if problems:
                raise RuntimeError("%s does not match the class model:\n  %s" % (rel, "\n  ".join(problems[:20])))
        size = sum(os.path.getsize(dest + ext) for ext in copied)
        total += size
        line = "%-34s bones %2d bodyparts %-40s skins %d verts %5d files %s size %d checksum %d" % (
            rel, len(mdl.bones), ",".join(bp.name for bp in mdl.bodyparts) or "-", mdl.numskinfamilies,
            len(vvd.vertices), "".join(copied), size, sums["mdl"])
        print(line)
        for w in warnings:
            print("    " + w)
        report.append(line)

    print("%d models, %d bytes" % (len(report), total))
    if not only:
        index = {
            "skin_families": sets["skin_families"],
            "restore": [{"class": e["class"], "bodygroups": e["bodygroups"], "model": e["model"]} for e in sets["sets"]],
        }
        with open(os.path.join(out, "index.json"), "w", encoding="utf-8", newline="\n") as f:
            json.dump(index, f, indent=1)
            f.write("\n")

    changed = scan_install(game_root, started)
    if changed:
        raise RuntimeError("files in the game install changed during the build:\n" + "\n".join(changed[:20]))
    print("game install untouched (%s)" % game_root)


if __name__ == "__main__":
    main()
