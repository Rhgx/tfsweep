import { TriangleAlert } from 'lucide-react';
import { MODE_KEYS } from '../api';
import type { ReactNode } from 'react';
import type { FlagKey, Mode, ModeKey, Options, Update, View } from '../api';
import { HelpTip } from '../components/HelpTip';
import { Segmented } from '../components/Segmented';
import { UpdatePicker } from '../components/UpdatePicker';

const MODES: readonly (readonly [Mode, string])[] = [
  ['off', 'Keep'],
  ['era', 'Newer'],
  ['all', 'All'],
];

interface Help {
  label: string;
  text: ReactNode;
}

const FLAG_HELP: Readonly<Record<Exclude<FlagKey, 'restore_headgear'>, Help>> = {
  killstreak_eyes: { label: 'About killstreak eyes', text: 'The glow from the eyes of a player on a killstreak.' },
  killstreak_sheens: {
    label: 'About killstreak sheens',
    text: 'The colored shine on Specialized and Professional Killstreak weapons.',
  },
  stat_clocks: { label: 'About stat clocks', text: 'The kill counter screen on Strange decorated weapons.' },
  australiums: {
    label: 'About Australiums',
    text: 'Australium weapons and the Golden Frying Pan draw with the stock weapon look instead of gold.',
  },
};

// Every unusual weapon effect came with the Gun Mettle Update, so "Newer" removes all of them or none and the
// row is a checkbox. A saved "era" still counts: it removes them when the era is before that update.
const WEAPON_EFFECTS_RELEASED = '2015-07-02';

interface RemovePageProps {
  opts: Options;
  view: View | null;
  updates: Update[];
  onChange: (patch: Partial<Options>) => void;
}

export function RemovePage({ opts, view, updates, onChange }: RemovePageProps) {
  const usesEra = MODE_KEYS.some((key) => opts[key] === 'era');
  const weaponEffects =
    opts.weapon_effects === 'all' ||
    (opts.weapon_effects === 'era' && opts.era !== '' && opts.era < WEAPON_EFFECTS_RELEASED);

  const mode = (key: ModeKey, label: string, help?: Help) => (
    <div className="row">
      <span className="label">
        <span id={`l-${key}`}>{label}</span>
        {help && <HelpTip {...help} />}
      </span>
      <Segmented name={key} value={opts[key]} choices={MODES} labelledBy={`l-${key}`} onChange={(m) => onChange({ [key]: m })} />
    </div>
  );

  // htmlFor keeps the checkbox the row's control: the help button inside is labelable too.
  const check = (id: string, label: string, help: Help, checked: boolean, set: (on: boolean) => void) => (
    <label className="row" htmlFor={`f-${id}`}>
      <span className="label">
        <span id={`l-${id}`}>{label}</span>
        <HelpTip {...help} />
      </span>
      <input
        id={`f-${id}`}
        type="checkbox"
        aria-labelledby={`l-${id}`}
        checked={checked}
        onChange={(e) => set(e.target.checked)}
      />
    </label>
  );
  const flag = (key: keyof typeof FLAG_HELP, label: string) =>
    check(key, label, FLAG_HELP[key], opts[key], (on) => onChange({ [key]: on }));

  return (
    <div className="columns">
      {/* Each group's heading names what it removes, so the panel needs no heading of its own. */}
      <section className="panel" aria-label="Remove">
        <div className="flags" role="group" aria-labelledby="h-items">
          <h2 className="head" id="h-items">
            Items
          </h2>
          {mode('cosmetics', 'Cosmetics')}
          {opts.cosmetics !== 'off' && (
            <div className="row">
              <span />
              <label className="check">
                <input
                  type="checkbox"
                  checked={opts.restore_headgear}
                  onChange={(e) => onChange({ restore_headgear: e.target.checked })}
                />
                Show default headgear
              </label>
            </div>
          )}
          {mode('action_items', 'Action items', {
            label: 'About action items',
            text: 'Items worn in the Action slot: Power Up Canteens, spellbooks, the ConTracker and similar.',
          })}
          {mode('festivizers', 'Festivizers')}
          {mode('botkillers', 'Botkillers')}
        </div>

        <div className="group flags" role="group" aria-labelledby="h-effects">
          <h2 className="head" id="h-effects">
            Effects
          </h2>
          {mode('cosmetic_effects', 'Unusual hats')}
          {mode('taunt_effects', 'Unusual taunts')}
          {mode('halloween_spells', 'Halloween spells', {
            label: 'About Halloween spells',
            text: 'Spell footprints, Exorcism ghosts and spectral flame embers.',
          })}
          {check(
            'weapon_effects',
            'Unusual weapons',
            { label: 'About unusual weapons', text: 'The Hot, Isotope, Cool and Energy Orb effects on decorated weapons.' },
            weaponEffects,
            (on) => onChange({ weapon_effects: on ? 'all' : 'off' }),
          )}
          {flag('killstreak_eyes', 'Killstreak eyes')}
          {view?.needs_preloader && opts.output === 'custom' && (
            <div className="notice">
              <TriangleAlert className="icon" aria-hidden="true" />
              <span>Some unusual effects need the Cueki's Preloader output</span>
              <button type="button" onClick={() => onChange({ output: 'preloader' })}>
                Switch
              </button>
            </div>
          )}
        </div>

        <div className="group flags" role="group" aria-labelledby="h-weapons">
          <h2 className="head" id="h-weapons">
            Weapons
          </h2>
          {mode('warpaints', 'War paints', {
            label: 'About war paints',
            text: (
              <>
                <span>Painted weapons look stock, in game and in the backpack and loadout.</span>
                <span>
                  Paints are removed per weapon. <strong>Newer</strong> removes them from weapons that got paints after
                  the chosen update: decorated weapons came in 2015, war paints for the rest in October 2017.
                </span>
                <span>Keep a weapon under Exceptions to see its paints again.</span>
              </>
            ),
          })}
          {flag('killstreak_sheens', 'Killstreak sheens')}
          {flag('stat_clocks', 'Stat clocks')}
          {flag('australiums', 'Australiums')}
        </div>
        {opts.output === 'custom' && view?.has_particles && !view.needs_preloader && (
          <p className="hint">
            On Valve's casual servers, particle removals only work through Cueki's Preloader (set on the Mods page).
          </p>
        )}
      </section>

      <div className="picker-cell">
        <UpdatePicker
          updates={updates}
          value={opts.era}
          disabled={!usesEra}
          onChange={(era) => onChange({ era })}
        />
      </div>
    </div>
  );
}
