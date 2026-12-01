// Themes are palettes in styles.css, picked by data-theme on the root
// element. The view's mode (system, light or dark) chooses between the
// reader's light theme and dark theme.

export type LightTheme = 'paper' | 'classic'
export type DarkTheme = 'ember' | 'graphite' | 'slate'
export type ThemeId = LightTheme | DarkTheme
export type Mode = 'light' | 'dark'

export interface ThemeInfo<T extends ThemeId> {
  id: T
  name: string
  // note is the theme's character, shown in Settings.
  note: string
}

export const lightThemes: ThemeInfo<LightTheme>[] = [
  { id: 'paper', name: 'Paper', note: 'Warm off-white' },
  { id: 'classic', name: 'Classic', note: 'Cool white' },
]

export const darkThemes: ThemeInfo<DarkTheme>[] = [
  { id: 'ember', name: 'Ember', note: 'Warm browns' },
  { id: 'graphite', name: 'Graphite', note: 'Neutral grays' },
  { id: 'slate', name: 'Slate', note: 'Blue-gray' },
]

export const defaultLightTheme: LightTheme = 'paper'
export const defaultDarkTheme: DarkTheme = 'ember'

// resolveTheme is the palette and mode the page shows. public/theme.js
// does the same before the page draws, so the two must agree.
export function resolveTheme(
  prefs: { theme: 'system' | Mode; lightTheme: LightTheme; darkTheme: DarkTheme },
  systemDark: boolean,
): { id: ThemeId; mode: Mode } {
  const mode: Mode = prefs.theme === 'system' ? (systemDark ? 'dark' : 'light') : prefs.theme
  return { id: mode === 'dark' ? prefs.darkTheme : prefs.lightTheme, mode }
}
