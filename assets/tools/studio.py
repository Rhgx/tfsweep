"""Readers for compiled Source models (.mdl v48, .vvd v4, .dx90.vtx v7, .phy).

Layouts follow public/studio.h and public/optimize.h from the Source SDK 2013. Only the parts
needed to extract body part meshes and to verify compiled output are read.
"""

import math
import struct

MDL_BONE_SIZE = 216
MDL_BODYPART_SIZE = 16
MDL_MODEL_SIZE = 148
MDL_MESH_SIZE = 116
MDL_TEXTURE_SIZE = 64
VVD_VERTEX_SIZE = 48

# optimize.h is #pragma pack(1)
VTX_HEADER_SIZE = 36
VTX_BODYPART_SIZE = 8
VTX_MODEL_SIZE = 8
VTX_LOD_SIZE = 12
VTX_MESH_SIZE = 9
VTX_STRIPGROUP_SIZE = 25
VTX_STRIP_SIZE = 27
VTX_VERTEX_SIZE = 9

STRIP_IS_TRILIST = 0x01


def _i32(data, off):
    return struct.unpack_from("<i", data, off)[0]


def _cstr(data, off):
    end = data.index(b"\0", off)
    return data[off:end].decode("latin1")


class Bone:
    def __init__(self, data, off):
        self.name = _cstr(data, off + _i32(data, off))
        self.parent = _i32(data, off + 4)
        self.pos = struct.unpack_from("<3f", data, off + 32)
        self.quat = struct.unpack_from("<4f", data, off + 44)
        self.rot = struct.unpack_from("<3f", data, off + 60)
        rows = struct.unpack_from("<12f", data, off + 96)
        # matrix3x4_t is stored row major: m[row][col], col 3 is translation
        self.pose_to_bone = [list(rows[0:4]), list(rows[4:8]), list(rows[8:12])]
        self.flags = _i32(data, off + 160)
        self.proctype = _i32(data, off + 164)


class Mesh:
    def __init__(self, data, off):
        self.material, self.modelindex, self.numvertices, self.vertexoffset = struct.unpack_from("<4i", data, off)
        self.numflexes = _i32(data, off + 16)
        self.materialtype = _i32(data, off + 24)
        self.meshid = _i32(data, off + 32)


class Model:
    def __init__(self, data, off):
        self.name = data[off:off + 64].split(b"\0", 1)[0].decode("latin1")
        self.nummeshes, self.meshindex, self.numvertices, self.vertexindex = struct.unpack_from("<4i", data, off + 72)
        self.numeyeballs = _i32(data, off + 100)
        self.meshes = [Mesh(data, off + self.meshindex + i * MDL_MESH_SIZE) for i in range(self.nummeshes)]


class BodyPart:
    def __init__(self, data, off):
        self.name = _cstr(data, off + _i32(data, off))
        self.nummodels, self.base, self.modelindex = struct.unpack_from("<3i", data, off + 4)
        self.models = [Model(data, off + self.modelindex + i * MDL_MODEL_SIZE) for i in range(self.nummodels)]


class MDL:
    def __init__(self, data):
        if data[:4] != b"IDST":
            raise ValueError("not an IDST model")
        self.version = _i32(data, 4)
        self.checksum = _i32(data, 8)
        self.name = data[12:76].split(b"\0", 1)[0].decode("latin1")
        self.length = _i32(data, 76)
        self.flags = _i32(data, 152)
        (numbones, boneindex, _nbc, _bci, self.numhitboxsets, _hbi, self.numlocalanim, _lai,
         self.numlocalseq, _lsi) = struct.unpack_from("<10i", data, 156)
        (numtextures, textureindex, numcdtextures, cdtextureindex, self.numskinref, self.numskinfamilies,
         skinindex, numbodyparts, bodypartindex) = struct.unpack_from("<9i", data, 204)
        self.numflexdesc = _i32(data, 260)
        self.bones = [Bone(data, boneindex + i * MDL_BONE_SIZE) for i in range(numbones)]
        self.textures = [_cstr(data, textureindex + i * MDL_TEXTURE_SIZE + _i32(data, textureindex + i * MDL_TEXTURE_SIZE))
                         for i in range(numtextures)]
        self.cdtextures = [_cstr(data, _i32(data, cdtextureindex + i * 4)) for i in range(numcdtextures)]
        self.skins = [list(struct.unpack_from("<%dh" % self.numskinref, data, skinindex + f * self.numskinref * 2))
                      for f in range(self.numskinfamilies)]
        self.bodyparts = [BodyPart(data, bodypartindex + i * MDL_BODYPART_SIZE) for i in range(numbodyparts)]


class VVD:
    def __init__(self, data):
        if data[:4] != b"IDSV":
            raise ValueError("not an IDSV vertex file")
        self.version = _i32(data, 4)
        self.checksum = _i32(data, 8)
        self.numlods = _i32(data, 12)
        self.numlodvertexes = struct.unpack_from("<8i", data, 16)
        numfixups, fixupstart, vertexstart, _tangentstart = struct.unpack_from("<4i", data, 48)
        raw = []
        for i in range(self.numlodvertexes[0]):
            off = vertexstart + i * VVD_VERTEX_SIZE
            weights = struct.unpack_from("<3f", data, off)
            bones = struct.unpack_from("<3B", data, off + 12)
            numbones = data[off + 15]
            pos = struct.unpack_from("<3f", data, off + 16)
            normal = struct.unpack_from("<3f", data, off + 28)
            uv = struct.unpack_from("<2f", data, off + 40)
            raw.append((pos, normal, uv, [(bones[k], weights[k]) for k in range(numbones)]))
        if numfixups == 0:
            self.vertices = raw
        else:
            # LOD 0 uses every fixup range in order (fixup.lod >= 0 always holds).
            self.vertices = []
            for i in range(numfixups):
                _lod, src, count = struct.unpack_from("<3i", data, fixupstart + i * 12)
                self.vertices.extend(raw[src:src + count])


class VTX:
    """Reads LOD 0 triangles per body part, model and mesh."""

    def __init__(self, data):
        self.version = _i32(data, 0)
        self.checksum = _i32(data, 16)
        self.numlods = _i32(data, 20)
        numbodyparts, bodypartoffset = struct.unpack_from("<2i", data, 28)
        self.bodyparts = []
        for b in range(numbodyparts):
            boff = bodypartoffset + b * VTX_BODYPART_SIZE
            nummodels, modeloffset = struct.unpack_from("<2i", data, boff)
            models = []
            for m in range(nummodels):
                moff = boff + modeloffset + m * VTX_MODEL_SIZE
                _numlods, lodoffset = struct.unpack_from("<2i", data, moff)
                loff = moff + lodoffset  # LOD 0
                nummeshes, meshoffset = struct.unpack_from("<2i", data, loff)
                meshes = []
                for me in range(nummeshes):
                    meoff = loff + meshoffset + me * VTX_MESH_SIZE
                    meshes.append(self._mesh_triangles(data, meoff))
                models.append(meshes)
            self.bodyparts.append(models)

    @staticmethod
    def _mesh_triangles(data, meoff):
        """Returns triangles as tuples of mesh-relative vertex ids (origMeshVertID)."""
        numstripgroups, sgoffset = struct.unpack_from("<2i", data, meoff)
        tris = []
        for g in range(numstripgroups):
            goff = meoff + sgoffset + g * VTX_STRIPGROUP_SIZE
            numverts, vertoffset, numindices, indexoffset, numstrips, stripoffset = struct.unpack_from("<6i", data, goff)
            orig = [struct.unpack_from("<H", data, goff + vertoffset + v * VTX_VERTEX_SIZE + 4)[0] for v in range(numverts)]
            indices = struct.unpack_from("<%dH" % numindices, data, goff + indexoffset)
            for s in range(numstrips):
                soff = goff + stripoffset + s * VTX_STRIP_SIZE
                sn, sidx = struct.unpack_from("<2i", data, soff)
                flags = data[soff + 18]
                if not flags & STRIP_IS_TRILIST:
                    raise ValueError("tristrip strips are not supported")
                # Strip indices address the strip group's vertex array directly.
                for t in range(sidx, sidx + sn, 3):
                    tris.append(tuple(orig[indices[t + k]] for k in range(3)))
        return tris


def phy_checksum(data):
    return _i32(data, 12)


# --- math helpers for bone transforms (3x4 row-major matrices) ---

def mat_invert(m):
    """Inverts a rigid 3x4 transform (rotation part assumed orthonormal)."""
    r = [[m[c][r] for c in range(3)] for r in range(3)]
    t = [-(r[i][0] * m[0][3] + r[i][1] * m[1][3] + r[i][2] * m[2][3]) for i in range(3)]
    return [r[0] + [t[0]], r[1] + [t[1]], r[2] + [t[2]]]


def mat_mul(a, b):
    out = []
    for i in range(3):
        row = []
        for j in range(4):
            v = a[i][0] * b[0][j] + a[i][1] * b[1][j] + a[i][2] * b[2][j]
            if j == 3:
                v += a[i][3]
            row.append(v)
        out.append(row)
    return out


def matrix_to_radian_euler(m):
    """Source MatrixAngles, returned as SMD order (x=roll, y=pitch, z=yaw) in radians."""
    forward = (m[0][0], m[1][0], m[2][0])
    left = (m[0][1], m[1][1], m[2][1])
    up = (m[0][2], m[1][2], m[2][2])
    xy = math.sqrt(forward[0] ** 2 + forward[1] ** 2)
    if xy > 0.001:
        yaw = math.atan2(forward[1], forward[0])
        pitch = math.atan2(-forward[2], xy)
        roll = math.atan2(left[2], up[2])
    else:
        yaw = math.atan2(-left[0], left[1])
        pitch = math.atan2(-forward[2], xy)
        roll = 0.0
    return roll, pitch, yaw
