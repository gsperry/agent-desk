import { createContext, useContext } from 'react'
import { opensInBrowser } from './model/fileview'
import type { PathRef } from './model/paths'

// OpenApp is where a file opens outside the viewer.
export type OpenApp = 'editor' | 'browser'

// PathOpener opens a file a transcript names: in the viewer, in VS Code
// when editor is asked for and available, or for an HTML page on the desk,
// in the browser.
export interface PathOpener {
  open: (ref: PathRef, editor: boolean) => void
  // editor is true when a Command-click can open VS Code (on the desk).
  editor: boolean
  // accepts reports whether a path gets a link at all; remote devices
  // only link files inside the session's folder.
  accepts: (ref: PathRef) => boolean
}

// OpenPathContext is null outside views that can open files, where links
// render as plain code.
export const OpenPathContext = createContext<PathOpener | null>(null)

export function useOpenPath(): PathOpener | null {
  return useContext(OpenPathContext)
}

// pathTitle is the hover text for a file link.
export function pathTitle(o: PathOpener, ref: PathRef): string {
  const at = ref.line ? ` at line ${String(ref.line)}` : ''
  if (o.editor && opensInBrowser(ref)) return `Open ${ref.path} in the browser; Command-click opens VS Code`
  return o.editor ? `View ${ref.path}${at}; Command-click opens VS Code` : `View ${ref.path}${at}`
}

// wantsEditor reads a click: Command (or Control) asks for VS Code.
export function wantsEditor(e: { metaKey: boolean; ctrlKey: boolean }): boolean {
  return e.metaKey || e.ctrlKey
}

// SessionDirContext is the session's directory, so paths inside it can be
// shown relative to it.
export const SessionDirContext = createContext<string | undefined>(undefined)

export function useSessionDir(): string | undefined {
  return useContext(SessionDirContext)
}
