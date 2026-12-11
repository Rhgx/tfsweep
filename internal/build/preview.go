package build

import "tfsweep/internal/preview"

// newPreviewer hands the indexed game to the preview package; it must run after index.
func (g *Game) newPreviewer() *preview.Previewer {
	effects := make([]preview.Effect, len(g.effects))
	for i, e := range g.effects {
		effects[i] = preview.Effect{Effect: e.Effect, Systems: e.systems}
	}
	return preview.New(preview.Source{
		TFDir:        g.tfDir,
		Archives:     g.archives,
		Schema:       g.schema,
		Effects:      effects,
		SystemFiles:  g.systemFiles,
		ModifiedPCFs: g.modifiedPCFs,
	})
}

// Previewer returns the game's effect previews.
func (g *Game) Previewer() *preview.Previewer { return g.preview }

// EffectBundle returns the particle data to preview an effect from Effects.
func (g *Game) EffectBundle(id int) (*preview.EffectBundle, error) { return g.preview.EffectBundle(id) }

// ParticleSprite returns a sprite of an effect bundle's materials as a PNG.
func (g *Game) ParticleSprite(name string) ([]byte, error) { return g.preview.ParticleSprite(name) }

// Figure returns a class model wearing a hat and holding a weapon, to preview effects on.
func (g *Game) Figure(class string) (*preview.Figure, error) { return g.preview.Figure(class) }

// Texture returns a texture of a figure as a PNG.
func (g *Game) Texture(path string, face int) ([]byte, error) { return g.preview.Texture(path, face) }
