package preview

// What the game tests in package preview_test read besides the exported API. They load the game with
// build.LoadGame, which imports this package, so they cannot be internal tests.

func (pv *Previewer) Effects() []Effect { return pv.effects }

func (pv *Previewer) SystemFiles(system string) []string { return pv.systemFiles[system] }

// SystemBundle builds the bundle starting at any system, also one that is not an effect's root.
func (pv *Previewer) SystemBundle(root string) (*EffectBundle, error) { return pv.systemBundle(root) }

// BoneOrigin is where a bone's PoseToBone matrix places the bone in model space.
func BoneOrigin(poseToBone [12]float32) [3]float32 {
	inv := mat34From(poseToBone).inverse()
	return [3]float32{float32(inv[3]), float32(inv[7]), float32(inv[11])}
}
