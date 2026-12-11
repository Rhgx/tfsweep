// The JSON API of internal/ui/api.go. Option names match build.Options.

export type Mode = 'off' | 'era' | 'all';
export type Output = 'custom' | 'preloader';

export type ModeKey =
  | 'cosmetics'
  | 'action_items'
  | 'festivizers'
  | 'botkillers'
  | 'warpaints'
  | 'cosmetic_effects'
  | 'taunt_effects'
  | 'weapon_effects'
  | 'halloween_spells';
export type FlagKey = 'restore_headgear' | 'killstreak_eyes' | 'killstreak_sheens' | 'stat_clocks' | 'australiums';
export type Kind = 'items' | 'effects' | 'warpaints' | 'sheens' | 'spells';
type IdListKey = `keep_${Kind}` | `remove_${Kind}`;

export const LISTS: Readonly<Record<Kind, readonly [IdListKey, IdListKey]>> = {
  items: ['keep_items', 'remove_items'],
  effects: ['keep_effects', 'remove_effects'],
  warpaints: ['keep_warpaints', 'remove_warpaints'],
  sheens: ['keep_sheens', 'remove_sheens'],
  spells: ['keep_spells', 'remove_spells'],
};

export interface Options extends Record<ModeKey, Mode>, Record<FlagKey, boolean>, Record<IdListKey, number[]> {
  era: string; // "YYYY-MM-DD", "" for today
  output: Output;
  out_path: string;
  preloader_path: string;
  keep_other_builds: boolean; // false: a build removes this tool's builds at other places
  // Not shown in the interface; sent back as it came.
  patch_names: boolean;
}

export const MODE_KEYS: readonly ModeKey[] = [
  'cosmetics',
  'cosmetic_effects',
  'taunt_effects',
  'weapon_effects',
  'halloween_spells',
  'action_items',
  'warpaints',
  'festivizers',
  'botkillers',
];

export interface OtherMod {
  name: string;
  title: string;
  shared: number;
  example: string;
  managed: boolean;
  error?: string;
}

export interface View {
  removes: boolean;
  needs_preloader: boolean;
  has_particles: boolean;
  installed: boolean;
  stale: boolean;
  changed: boolean;
  out_path: string;
  status_error?: string;
  others: OtherMod[];
  others_error?: string;
  other_builds: string[]; // this tool's builds at other places, which a build replaces
}

// A named update, or a saved date that is not one (name "").
export interface Update {
  date: string;
  name: string;
  image: boolean;
  cosmetics: number;
  action_items: number;
  effects: number;
}

export const OTHER_FOLDER = 'other';

export interface Folder {
  date: string; // the update's date, or OTHER_FOLDER
  name: string;
  image: boolean;
  items: number;
  effects: number;
}

export interface FolderSection {
  title: string;
  kind: 'items' | 'effects'; // the exception lists its rows go in
  rows: SearchRow[];
}

export interface State {
  options: Options;
  config_error?: string;
  updates: Update[]; // newest first
  folders: Folder[]; // newest first
  view: View | null;
  view_error?: string;
}

export interface BuildResult {
  view: View;
  bytes: number;
  seconds: number;
  out_path: string;
  warnings: string[];
  replaced: string[]; // the older builds it removed
}

export interface SetAsideResult {
  view: View;
  moved_to: string;
}

export type Override = 'keep' | 'remove' | '';

export interface SearchRow {
  id: number;
  name: string;
  released: string;
  icon?: string;
  type?: string; // effects: what carries the effect
  also?: string; // weapons: the other weapons kept or removed with it
  removed: boolean;
  override: Override;
}

export interface SearchRequest {
  options: Options;
  kind: Kind;
  q: string;
  include: number[];
}

function errorMessage(data: unknown): string | undefined {
  if (typeof data === 'object' && data !== null && 'error' in data && typeof data.error === 'string') {
    return data.error;
  }
  return undefined;
}

// Responses come from this page's own server, so their shape is taken as declared.
async function call<T>(path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { credentials: 'same-origin' };
  if (body !== undefined) {
    init.method = 'POST';
    init.headers = { 'Content-Type': 'application/json' };
    init.body = JSON.stringify(body);
  }
  const res = await fetch(path, init);
  const data: unknown = await res.json().catch(() => null);
  if (!res.ok) throw new Error(errorMessage(data) ?? `${path}: HTTP ${res.status}`);
  return data as T;
}

type SavedOptions = Omit<Options, IdListKey> & Record<IdListKey, number[] | null>;

export async function getState(): Promise<State> {
  const state = await call<Omit<State, 'options'> & { options: SavedOptions }>('/api/state');
  const saved = state.options;
  // Empty lists arrive as null.
  const lists = Object.fromEntries(
    Object.values(LISTS).flat().map((key) => [key, saved[key] ?? []]),
  ) as Record<IdListKey, number[]>;
  const options: Options = { ...saved, ...lists };
  return { ...state, options };
}

export const saveOptions = (options: Options) => call<View>('/api/options', options);
export const build = (options: Options) => call<BuildResult>('/api/build', options);
export const uninstall = (options: Options) => call<View>('/api/uninstall', options);
export const setAside = (options: Options, name: string) => call<SetAsideResult>('/api/set-aside', { options, name });
export const search = (request: SearchRequest) => call<SearchRow[]>('/api/search', request);
export const folder = (options: Options, kind: 'items' | 'effects', date: string) =>
  call<FolderSection[]>('/api/folder', { options, kind, date });

export const iconUrl = (path: string) => `/api/icon?size=64&path=${encodeURIComponent(path)}`;
export const updateImageUrl = (date: string) => `/api/update-image?date=${date}`;

export function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
