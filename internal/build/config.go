package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"tfsweep/internal/eras"
)

// ToolVersion is recorded in every build's manifest. Release builds set it with
// -ldflags "-X tfsweep/internal/build.ToolVersion=<version>".
var ToolVersion = "dev"

// DefaultOptions are the choices of a first run: every cosmetic removed with the default headgear drawn
// instead, everything else kept, written as a VPK for tf/custom.
func DefaultOptions() Options {
	return Options{
		Era:             "",
		Cosmetics:       ModeAll,
		RestoreHeadgear: true,
		ActionItems:     ModeOff,
		Festivizers:     ModeOff,
		Botkillers:      ModeOff,
		Warpaints:       ModeOff,
		CosmeticEffects: ModeOff,
		TauntEffects:    ModeOff,
		WeaponEffects:   ModeOff,
		HalloweenSpells: ModeOff,
		Output:          OutputCustom,
	}
}

// DefaultOutPath is where a build goes when the options name no place: tf/custom/tfsweep.vpk, or the
// preloader findPreloader finds ("" when there is none).
func DefaultOutPath(tfDir string, out Output) string {
	switch out {
	case OutputPreloader:
		return findPreloader()
	default:
		return filepath.Join(tfDir, "custom", "tfsweep.vpk")
	}
}

func configDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("build: config directory: %w", err)
	}
	return filepath.Join(dir, "tfsweep"), nil
}

func configPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// LoadConfig reads the saved options. A missing file gives DefaultOptions; fields missing from the file
// keep their defaults.
func LoadConfig() (Options, error) {
	path, err := configPath()
	if err != nil {
		return Options{}, err
	}
	return loadConfigFile(path)
}

func loadConfigFile(path string) (Options, error) {
	opts := DefaultOptions()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return opts, nil
	}
	if err != nil {
		return Options{}, fmt.Errorf("build: read config: %w", err)
	}
	if err := json.Unmarshal(data, &opts); err != nil {
		return Options{}, fmt.Errorf("build: parse config %s: %w", path, err)
	}
	return opts, nil
}

// SaveConfig stores the options for the next run. The file is replaced atomically.
func SaveConfig(opts Options) error {
	path, err := configPath()
	if err != nil {
		return err
	}
	return saveConfigFile(path, opts)
}

func saveConfigFile(path string, opts Options) error {
	data, err := json.MarshalIndent(opts, "", "  ")
	if err != nil {
		return fmt.Errorf("build: encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("build: save config: %w", err)
	}
	if err := writeFileAtomic(path, append(data, '\n')); err != nil {
		return fmt.Errorf("build: save config: %w", err)
	}
	return nil
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// Valid reports whether m is one of the three modes. The empty mode is not; Normalized makes it ModeOff.
func (m Mode) Valid() bool {
	switch m {
	case ModeOff, ModeEra, ModeAll:
		return true
	}
	return false
}

// ModeField is the mode of one category in Options.
type ModeField struct {
	Name string // the field's JSON name, such as "action_items"
	Mode *Mode
}

// ModeFields returns the mode of every category in o, in the order of the Options fields.
func (o *Options) ModeFields() []ModeField {
	return []ModeField{
		{"cosmetics", &o.Cosmetics},
		{"action_items", &o.ActionItems},
		{"festivizers", &o.Festivizers},
		{"botkillers", &o.Botkillers},
		{"warpaints", &o.Warpaints},
		{"cosmetic_effects", &o.CosmeticEffects},
		{"taunt_effects", &o.TauntEffects},
		{"weapon_effects", &o.WeaponEffects},
		{"halloween_spells", &o.HalloweenSpells},
	}
}

// Normalized returns o with ModeOff for an empty mode and OutputCustom for an empty output.
func (o Options) Normalized() Options {
	for _, f := range o.ModeFields() {
		if *f.Mode == "" {
			*f.Mode = ModeOff
		}
	}
	if o.Output == "" {
		o.Output = OutputCustom
	}
	return o
}

// Validate rejects options a build cannot use. Empty modes and outputs are accepted as their defaults.
func (o Options) Validate() error {
	if o.Era != "" && !eras.ValidDate(o.Era) {
		return fmt.Errorf("build: era %q is not a YYYY-MM-DD date", o.Era)
	}
	for _, f := range o.ModeFields() {
		if *f.Mode != "" && !f.Mode.Valid() {
			return fmt.Errorf("build: %s mode %q is not off, era or all", f.Name, *f.Mode)
		}
	}
	switch o.Output {
	case "", OutputCustom, OutputPreloader:
	default:
		return fmt.Errorf("build: output %q is not custom or preloader", o.Output)
	}
	return nil
}

func (o Options) output() Output {
	if o.Output == "" {
		return OutputCustom
	}
	return o.Output
}
