// Package build turns the user's choices into a mod: it plans which game files to replace and writes them
// as a VPK for tf/custom or installs them into Cueki's Preloader.
package build

import (
	"tfsweep/internal/eras"
	"tfsweep/internal/preview"
	"tfsweep/internal/schema"
	"tfsweep/internal/vpk"
)

// Mode says how a category is handled.
type Mode string

const (
	ModeOff Mode = "off" // keep everything in the category
	ModeEra Mode = "era" // remove what came out after Options.Era
	ModeAll Mode = "all" // remove everything in the category
)

// Output selects the kind of mod written.
type Output string

const (
	OutputCustom    Output = "custom"    // one VPK in tf/custom
	OutputPreloader Output = "preloader" // an addon and a particle mod in Cueki's Preloader
)

// Options are the user's choices, saved between runs (see LoadConfig and SaveConfig).
type Options struct {
	Era string `json:"era"` // "YYYY-MM-DD"; used by categories in ModeEra

	Cosmetics       Mode `json:"cosmetics"`        // head and misc items
	RestoreHeadgear bool `json:"restore_headgear"` // draw the default part a removed cosmetic used to hide
	ActionItems     Mode `json:"action_items"`     // canteens, spellbooks and other action slot items
	Festivizers     Mode `json:"festivizers"`      // festivizer lights on weapons
	Botkillers      Mode `json:"botkillers"`       // MvM loot attachments (botkiller heads and similar)
	Warpaints       Mode `json:"warpaints"`        // war paints and weapon skins (WeaponSkin proxy)

	CosmeticEffects Mode `json:"cosmetic_effects"` // unusual hat effects
	TauntEffects    Mode `json:"taunt_effects"`    // unusual taunt effects
	WeaponEffects   Mode `json:"weapon_effects"`   // unusual weapon effects
	KillstreakEyes  bool `json:"killstreak_eyes"`  // killstreak eye glows

	KillstreakSheens bool `json:"killstreak_sheens"` // killstreak weapon sheens (AnimatedWeaponSheen proxy and sheen pass)
	HalloweenSpells  Mode `json:"halloween_spells"`  // spell footprints, Exorcism ghosts and spectral flame embers
	StatClocks       bool `json:"stat_clocks"`       // the stat clock on strange decorated weapons (statClockModel)
	Australiums      bool `json:"australiums"`       // Australium weapons drawn like the stock weapon (australium.go)

	KeepItems     []int `json:"keep_items"`     // item definition indexes always kept
	RemoveItems   []int `json:"remove_items"`   // item definition indexes always removed
	KeepEffects   []int `json:"keep_effects"`   // effect ids always kept
	RemoveEffects []int `json:"remove_effects"` // effect ids always removed
	// Weapons (any definition index of their items, see WeaponInfo) whose war paints or sheen are always
	// kept or removed, and spells (SpellInfo ids) always kept or removed.
	KeepWarpaints   []int `json:"keep_warpaints"`
	RemoveWarpaints []int `json:"remove_warpaints"`
	KeepSheens      []int `json:"keep_sheens"`
	RemoveSheens    []int `json:"remove_sheens"`
	KeepSpells      []int `json:"keep_spells"`
	RemoveSpells    []int `json:"remove_spells"`

	Output  Output `json:"output"`
	OutPath string `json:"out_path"` // the custom VPK; "" means tf/custom/tfsweep.vpk
	// Cueki's Preloader folder (its own folder, its userdata folder or its mods folder); "" looks
	// for a standard install.
	PreloaderPath string `json:"preloader_path"`
	// KeepOtherBuilds leaves this tool's builds at other places alone; by default a build removes them,
	// so one build is installed at a time.
	KeepOtherBuilds bool `json:"keep_other_builds"`

	// PatchNames gives every replaced model its own internal name. The SDK harness (testing/sdk) found no
	// difference in game, so only the saved settings file can turn it on; the UI and CLI do not offer it.
	PatchNames bool `json:"patch_names"`
}

// Game is the installed game, loaded once and shared by many Plan calls, so Plan must be fast.
// The fields are only read after LoadGame, so concurrent Plan calls are safe.
type Game struct {
	tfDir    string
	patch    int
	archives []*vpk.Archive // the game's own VPKs in search order

	schema *schema.Schema
	loc    map[string]string
	eras   *eras.Data

	items     []*schema.Item       // every removable item, by definition index
	itemByDef map[int]*schema.Item // the same items
	paths     []*pathInfo          // every model path a removable role touches, sorted by path
	effects   []effectInfo         // effects of the four removable groups, schema order
	keptSys   map[string]bool      // systems of effects that are never removed (other_particles)

	restoreModels map[string]*restoreModel // by restore key, every model some path may use

	// Class -> its zombie skin materials -> the normal material in each one's place (zombie.go), and
	// why a class has none.
	zombieSkins map[string]map[string]string
	zombieErrs  []string

	// Particle files: system name -> files defining it, and files modified in place by another tool.
	systemFiles  map[string][]string
	modifiedPCFs map[string]bool
	brokenPCFs   []SkippedFile // particle files that could not be parsed

	// Materials with a WeaponSkin proxy, materials with an AnimatedWeaponSheen proxy, and candidates
	// that could not be parsed.
	warpaints []string
	sheens    []string
	badVMTs   []string
	// War paint and sheen materials grouped separately by weapon, see weapons.go.
	paintWeapons, sheenWeapons   []*weaponGroup
	paintWeaponOf, sheenWeaponOf map[int]*weaponGroup
	// War paint and sheen material -> the weapon drawing it; materials of no weapon are missing.
	paintWeapon, sheenWeapon map[string]*weaponGroup
	// Paint kit material -> the stock weapon material a removed paint writes in its place; see
	// indexPaintStock.
	paintStock map[string]string
	// Weapon models with Australium (gold) skins.
	australium []australiumModel

	hasFile func(path string) bool

	// Effect previews, which read the fields above and cache what they read under their own lock.
	preview *preview.Previewer
}

// ItemInfo describes one item for lists and search.
type ItemInfo struct {
	DefIndex int      `json:"def_index"`
	Name     string   `json:"name"`     // localized English name, schema name when missing
	Released string   `json:"released"` // "YYYY-MM-DD", "" when unknown
	Slot     string   `json:"slot"`
	Classes  []string `json:"classes"`
	Icon     string   `json:"icon"` // image_inventory path, "" when none
}

// EffectInfo describes one unusual effect for lists and search.
type EffectInfo struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Group    string `json:"group"`    // schema group, e.g. "cosmetic_unusual_effects"
	Released string `json:"released"` // "" when unknown
}

// SpellInfo is a Halloween spell whose effects can be kept or removed on its own.
type SpellInfo struct {
	ID   int    `json:"id"` // the schema attribute that casts it
	Name string `json:"name"`
}

// Conflict is a model path shared by items where some would be removed and some kept. Keeping wins.
type Conflict struct {
	Path    string `json:"path"`
	Kept    []int  `json:"kept"`
	Removed []int  `json:"removed"`
}

// SkippedFile is a game file that could not be used, for example a particle file another tool modified in place.
type SkippedFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Plan is what a build would do with the given options. Computing it writes nothing.
type Plan struct {
	RemovedItems   map[int]bool `json:"removed_items"`   // def index -> removed
	RemovedEffects map[int]bool `json:"removed_effects"` // effect id -> removed
	// Weapon (WeaponInfo.DefIndex) -> its war paints or sheen removed, and spell id -> removed.
	RemovedWarpaints map[int]bool `json:"removed_warpaints"`
	RemovedSheens    map[int]bool `json:"removed_sheens"`
	RemovedSpells    map[int]bool `json:"removed_spells"`

	HiddenPaths   int `json:"hidden_paths"`   // model paths replaced by the stub
	RestoredPaths int `json:"restored_paths"` // model paths replaced by a restore model
	Systems       int `json:"systems"`        // particle systems hollowed
	Materials     int `json:"materials"`      // weapon materials edited (war paint drawn over, sheen removed)
	SkinMaterials int `json:"skin_materials"` // zombie skin materials pointed at the normal ones (removed Voodoo-Cursed Souls)
	Australiums   int `json:"australiums"`    // weapon models whose Australium skins are made stock
	Files         int `json:"files"`          // files the output will contain

	Conflicts []Conflict    `json:"conflicts"`
	Unknown   []int         `json:"unknown"` // removed items with no release date
	Skipped   []SkippedFile `json:"skipped"`
	Warnings  []string      `json:"warnings"`
}

// Result is a finished build.
type Result struct {
	Plan     *Plan    `json:"plan"`
	OutPath  string   `json:"out_path"`
	Bytes    int64    `json:"bytes"`
	Replaced []string `json:"replaced"` // this tool's builds at other places that the build removed
}

// OtherMod is another mod at the output location (tf/custom, or the preloader's mods folder) that
// replaces some of the files a build replaces.
type OtherMod struct {
	Name    string `json:"name"`    // path below the location: "x.vpk", "folder", "addons/folder" or "particles/folder"
	Title   string `json:"title"`   // what the user knows it as: the file or folder name, or the addon's name in the preloader
	Shared  int    `json:"shared"`  // files both replace
	Example string `json:"example"` // one of them, "" when the mod could not be read
	// Settled in the preloader rather than by setting the mod aside: the preloader's own VPK in tf/custom,
	// or a preloader particle mod (its particle list picks one mod per file).
	Managed bool   `json:"managed"`
	Error   string `json:"error,omitempty"`
}

// Status compares an existing build with the installed game.
type Status struct {
	OutPath      string   `json:"out_path"` // the custom VPK, or the preloader's mods folder
	Exists       bool     `json:"exists"`
	BuiltPatch   int      `json:"built_patch"`   // game PatchVersion the build was made for, 0 when unknown
	GamePatch    int      `json:"game_patch"`    // installed PatchVersion
	Stale        bool     `json:"stale"`         // built for another game version
	ToolVersion  string   `json:"tool_version"`  // tool version that made the build
	BuiltOptions *Options `json:"built_options"` // options stored in the build's manifest
	// This tool's builds at other places, which a build removes unless Options.KeepOtherBuilds.
	OtherBuilds []string `json:"other_builds"`
}
