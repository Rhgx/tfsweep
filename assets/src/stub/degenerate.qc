// The stub model: one bone (bip_head), one zero-area triangle, one idle sequence, tiny collision model.
// The triangle uses hlmv/shadow from hl2_misc.vpk: an opaque UnlitGeneric material with no
// textures, so the game loads nothing beyond its small VMT.
$modelname "tfsweep/stub.mdl"
$cdmaterials "hlmv"
$body "stub" "degenerate.smd"
$sequence "idle" "bone.smd" fps 30
$collisionmodel "collision.smd"
{
	$mass 1
}
// Unusual effects anchor to an attachment named "unusual" (CEconEntity::UpdateSingleParticleSystem), and
// stock hats put it on bip_head. Without it they fall back to the first merged bone.
$attachment "unusual" "bip_head" 0 0 0 rotate 0 0 0
