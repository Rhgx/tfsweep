package preview

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"strings"

	"tfsweep/internal/mdl"
	"tfsweep/internal/schema"
	"tfsweep/internal/vtf"
)

// Preview figures: a class model wearing a hat and holding a weapon, posed as in the loadout panel.
// Hat effects follow the hat's root bone, taunt effects the player's origin, killstreak eye glows the
// eyeglow_L attachment.

// figureHat is the hat a figure wears: Bill's Hat, which every class can wear.
const figureHat = 126

// ErrUnknownClass is returned by Figure for a name that is not one of the nine classes.
var ErrUnknownClass = errors.New("unknown class")

// Figure is a posed class model with the hat it wears and the weapon it holds, all in the class model's
// bind pose space.
type Figure struct {
	Player *Model
	Hat    *Model // nil when the class has no model of the hat
	Weapon *Model
}

// Model is a model's LOD 0 mesh, with the texture of each part.
type Model struct {
	Path        string
	Bones       []mdl.Bone
	Attachments []mdl.Attachment
	Hitboxes    []mdl.Hitbox
	Parts       []ModelPart
	anims       *mdl.Animations // the model's bones and sequences, for posing
}

// ModelPart is the triangles of one material.
type ModelPart struct {
	mdl.Part
	Material *ModelMaterial // nil when the model's material is missing
}

// Figure returns the figure of a class ("soldier", "demoman", ...), in the red team's colors.
func (pv *Previewer) Figure(class string) (*Figure, error) {
	if _, ok := figureWeapons[class]; !ok {
		return nil, fmt.Errorf("%w %q", ErrUnknownClass, class)
	}
	return cached(&pv.cache.mu, &pv.cache.figures, class, func() (*Figure, error) {
		hat := redModel(pv.schema.Items[figureHat], class)
		// The hat hides the player's own headgear, as it does in game.
		hidden := map[string]int{}
		if hat != nil {
			for _, bg := range hat.Bodygroups {
				hidden[bg] = 1
			}
		}
		playerPath := "models/player/" + schema.ClassModelName(class) + ".mdl"
		player, err := pv.model(playerPath, hidden, 0)
		if err != nil {
			return nil, err
		}
		weaponItem := pv.schema.Items[figureWeapons[class]]
		weaponUse := redModel(weaponItem, class)
		if weaponUse == nil {
			return nil, fmt.Errorf("preview: no model of weapon %d for the %s", figureWeapons[class], class)
		}
		weapon, err := pv.model(weaponUse.Path, nil, weaponUse.SkinRed)
		if err != nil {
			return nil, err
		}

		files, err := pv.animSources(playerPath)
		if err != nil {
			return nil, err
		}
		pose, err := standPose(files, "ACT_MP_STAND_"+strings.ToUpper(weaponItem.Slot))
		if err != nil {
			return nil, fmt.Errorf("preview: %s: %w", playerPath, err)
		}
		// Poses are in model space; vertices are in bind pose space, related to it by the root bone.
		toBindSpace := mat34From(player.Bones[0].PoseToBone).inverse().mul(bindPose(player.anims.Bones)[0].inverse())
		inBindSpace := func(p []mat34) []mat34 {
			out := make([]mat34, len(p))
			for i, m := range p {
				out[i] = toBindSpace.mul(m)
			}
			return out
		}
		attached := func(m *Model) (*Model, error) {
			p, err := mergedPose(m.anims, player.anims.Bones, pose)
			if err != nil {
				return nil, fmt.Errorf("preview: %s: %w", m.Path, err)
			}
			return skinned(m, inBindSpace(p)), nil
		}
		f := &Figure{Player: skinned(player, inBindSpace(pose))}
		if f.Weapon, err = attached(weapon); err != nil {
			return nil, err
		}
		if hat != nil {
			m, err := pv.model(hat.Path, nil, hat.SkinRed)
			if err != nil {
				return nil, err
			}
			if f.Hat, err = attached(m); err != nil {
				return nil, err
			}
		}
		return f, nil
	})
}

// redModel returns the model an item shows on a class in RED's colors, without styles, or nil.
func redModel(it *schema.Item, class string) *schema.ModelUse {
	if it == nil {
		return nil
	}
	for i, m := range it.Models {
		if (m.Class == class || m.Class == "") && m.Style <= 0 && m.Team != "blue" {
			return &it.Models[i]
		}
	}
	return nil
}

// model reads a model from the game VPKs and resolves its materials.
func (pv *Previewer) model(path string, bodygroups map[string]int, skin int) (*Model, error) {
	stem := strings.TrimSuffix(path, ".mdl")
	files := make([][]byte, 3)
	for i, ext := range []string{".mdl", ".vvd", ".dx90.vtx"} {
		data, err := pv.readGameFile(stem + ext)
		if err != nil {
			return nil, err
		}
		files[i] = data
	}
	h, err := mdl.ReadHeader(files[0])
	if err != nil {
		return nil, fmt.Errorf("preview: %s: %w", path, err)
	}
	mesh, err := mdl.ReadMesh(files[0], files[1], files[2], bodygroups, skin)
	if err != nil {
		return nil, fmt.Errorf("preview: %s: %w", path, err)
	}
	anims, err := mdl.ReadAnimations(files[0])
	if err != nil {
		return nil, fmt.Errorf("preview: %s: %w", path, err)
	}
	out := &Model{Path: path, Bones: mesh.Bones, Attachments: mesh.Attachments, Hitboxes: mesh.Hitboxes, anims: anims}
	for _, p := range mesh.Parts {
		part := ModelPart{Part: p}
		if vmt := pv.resolveMaterial(p.Material, h.MaterialDirs); vmt != "" {
			if part.Material, err = pv.modelMaterial(vmt); err != nil {
				return nil, fmt.Errorf("preview: %s: %w", vmt, err)
			}
		}
		out.Parts = append(out.Parts, part)
	}
	return out, nil
}

// ErrBadTexturePath is returned by Texture for a path that is not a plain "materials/....vtf" game path.
var ErrBadTexturePath = errors.New("invalid texture path")

const textureCacheLimit = 96 << 20

// Texture returns one face of a VTF from the game (the largest mipmap of its first frame) as a PNG,
// with its alpha channel as stored: model shaders read masks from it.
func (pv *Previewer) Texture(path string, face int) ([]byte, error) {
	name, ok := SpriteName(strings.TrimSuffix(path, ".vtf"))
	if !ok || !strings.HasPrefix(path, "materials/") || !strings.HasSuffix(path, ".vtf") || face < 0 || face > 5 {
		return nil, ErrBadTexturePath
	}
	key := fmt.Sprintf("%s#%d", name, face)
	c := &pv.cache
	c.mu.Lock()
	data, ok := c.textures[key]
	c.mu.Unlock()
	if ok {
		return data, nil
	}
	file, err := pv.readSpriteFile(path)
	if err != nil {
		return nil, err
	}
	img, err := vtf.DecodeFace(file, face)
	if err != nil {
		return nil, fmt.Errorf("preview: %s: %w", path, err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("preview: encode %s: %w", path, err)
	}
	data = buf.Bytes()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.textures == nil || c.textureBytes+len(data) > textureCacheLimit {
		c.textures, c.textureBytes = map[string][]byte{}, 0
	}
	c.textures[key] = data
	c.textureBytes += len(data)
	return data, nil
}
