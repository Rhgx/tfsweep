"""Checks a compiled restore model against the class model parts it was extracted from.

Every compiled bone must exist in the class model with the same name and bind pose, every
compiled triangle must match a source triangle (positions, normals, texture coordinates, winding,
bone weights by bone name), and the skin families must alternate RED and BLU.
"""

import collections

import studio

POS_TOL = 1e-3
NORMAL_TOL = 1e-3
UV_TOL = 1e-4
WEIGHT_TOL = 1e-3
POSE_TOL = 1e-3
CELL = 0.05


def _cell(pos):
    return tuple(int(c // CELL) for c in pos)


def _weights_by_name(bones, weights):
    return sorted((bones[b].name, w) for b, w in weights)


class _VertexIndex:
    """Source vertices that agree within tolerance share one id, so vertices studiomdl welds
    together compare equal; lookup is tolerance based."""

    def __init__(self, vertices, bones):
        self.ids = {}
        self.grid = collections.defaultdict(list)
        self.items = []
        for v in vertices:
            key = (v[0], v[1], v[2])
            if key in self.ids:
                continue
            weights = _weights_by_name(bones, v[3])
            vid = self.find(v[0], v[1], v[2], weights)
            if vid is None:
                vid = len(self.items)
                self.items.append((v[0], v[1], v[2], weights))
                self.grid[_cell(v[0])].append(vid)
            self.ids[key] = vid

    def exact(self, v):
        return self.ids[(v[0], v[1], v[2])]

    def find(self, pos, normal, uv, weights):
        cx, cy, cz = _cell(pos)
        for dx in (-1, 0, 1):
            for dy in (-1, 0, 1):
                for dz in (-1, 0, 1):
                    for vid in self.grid.get((cx + dx, cy + dy, cz + dz), ()):
                        p, n, t, w = self.items[vid]
                        if (max(abs(a - b) for a, b in zip(p, pos)) <= POS_TOL
                                and max(abs(a - b) for a, b in zip(n, normal)) <= NORMAL_TOL
                                and max(abs(a - b) for a, b in zip(t, uv)) <= UV_TOL
                                and len(w) == len(weights)
                                and all(a[0] == b[0] and abs(a[1] - b[1]) <= WEIGHT_TOL for a, b in zip(w, weights))):
                            return vid
        return None


def _canonical(tri):
    """Rotate so the smallest id comes first; keeps the winding."""
    i = tri.index(min(tri))
    return tri[i:] + tri[:i]


def _model_triangles(mdl, vvd, vtx, bodypart_index, model_index):
    model = mdl.bodyparts[bodypart_index].models[model_index]
    first = model.vertexindex // studio.VVD_VERTEX_SIZE
    for mesh_index, mesh in enumerate(model.meshes):
        for tri in vtx.bodyparts[bodypart_index][model_index][mesh_index]:
            yield mesh, [vvd.vertices[first + mesh.vertexoffset + v] for v in tri]


def compare_restore(compiled, source, parts, families):
    """compiled and source are (MDL, VVD, VTX) tuples. Returns a list of problems (empty when equal)."""
    cmdl, cvvd, cvtx = compiled
    smdl, svvd, svtx = source
    problems = []

    by_name = {b.name: b for b in smdl.bones}
    for b in cmdl.bones:
        src = by_name.get(b.name)
        if src is None:
            problems.append("bone %s is not in the class model" % b.name)
            continue
        diff = max(abs(src.pose_to_bone[i][j] - b.pose_to_bone[i][j]) for i in range(3) for j in range(4))
        if diff > POSE_TOL:
            problems.append("bone %s bind pose differs by %.5f" % (b.name, diff))

    names = [bp.name.lower() for bp in cmdl.bodyparts]
    if names != list(parts):
        problems.append("body parts %s, expected %s" % (names, list(parts)))
        return problems
    source_index = {bp.name.lower(): i for i, bp in enumerate(smdl.bodyparts)}

    for part_i, part in enumerate(parts):
        sbp = source_index[part]
        verts = [v for _mesh, tri in _model_triangles(smdl, svvd, svtx, sbp, 0) for v in tri]
        index = _VertexIndex(verts, smdl.bones)
        expected = collections.Counter()
        materials = {}
        for mesh, tri in _model_triangles(smdl, svvd, svtx, sbp, 0):
            key = _canonical(tuple(index.exact(v) for v in tri))
            expected[key] += 1
            materials[key] = smdl.textures[smdl.skins[0][mesh.material]]
        got = collections.Counter()
        for mesh, tri in _model_triangles(cmdl, cvvd, cvtx, part_i, 0):
            ids = []
            for pos, normal, uv, weights in tri:
                vid = index.find(pos, normal, uv, _weights_by_name(cmdl.bones, weights))
                if vid is None:
                    problems.append("%s: compiled vertex at %s has no source match" % (part, tuple(round(c, 3) for c in pos)))
                    break
                ids.append(vid)
            else:
                key = _canonical(tuple(ids))
                got[key] += 1
                material = cmdl.textures[cmdl.skins[0][mesh.material]]
                if materials.get(key, material) != material:
                    problems.append("%s: triangle material %s, expected %s" % (part, material, materials[key]))
        if got != expected:
            missing = sum((expected - got).values())
            extra = sum((got - expected).values())
            problems.append("%s: %d source triangles missing, %d unexpected" % (part, missing, extra))

    if cmdl.numskinfamilies != families:
        problems.append("%d skin families, expected %d" % (cmdl.numskinfamilies, families))
    used_refs = sorted({mesh.material for bp in cmdl.bodyparts for m in bp.models for mesh in m.meshes})
    red = [cmdl.textures[cmdl.skins[0][r]] for r in used_refs]
    blue = [cmdl.textures[cmdl.skins[1][r]] for r in used_refs]
    src_pairs = {smdl.textures[smdl.skins[0][r]]: smdl.textures[smdl.skins[1][r]] for r in range(smdl.numskinref)}
    if blue != [src_pairs.get(name) for name in red]:
        problems.append("BLU family textures %s do not match the class model for %s" % (blue, red))
    for f in range(cmdl.numskinfamilies):
        row = [cmdl.textures[cmdl.skins[f][r]] for r in used_refs]
        if row != (red if f % 2 == 0 else blue):
            problems.append("skin family %d is %s" % (f, row))
    return problems
