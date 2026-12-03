// asTyped keeps a text field's value exactly as typed. macOS, in the Mac
// app's web view, otherwise capitalizes the first letter, corrects words
// and underlines spelling, which breaks model names, effort levels, paths
// and commands, and rewrites what the user writes to an agent. Every text
// field spreads it; an e2e test checks none is missed.
export const asTyped = { autoCorrect: 'off', autoCapitalize: 'off', spellCheck: false } as const
