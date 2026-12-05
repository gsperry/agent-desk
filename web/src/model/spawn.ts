import type { GroupView, Project, SessionView, SpawnRequest } from '../types'

// directorySuggestions lists directories the new session form offers:
// project roots, group directories and session directories, most used first.
export function directorySuggestions(sessions: SessionView[], groups: GroupView[]): string[] {
  const count = new Map<string, number>()
  const add = (d: string | undefined, weight: number) => {
    if (!d) return
    count.set(d, (count.get(d) ?? 0) + weight)
  }
  for (const s of sessions) {
    if (s.project.kind !== 'group') add(s.project.root, s.archived ? 0.5 : 2)
    add(s.directory, s.archived ? 0.5 : 1)
  }
  for (const g of groups) add(g.directory, 1)
  return [...count.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([d]) => d)
}

// tilde writes a path under home as ~/…, the way it is usually typed.
export function tilde(path: string, home: string | undefined): string {
  if (!home) return path
  const h = home.replace(/\/+$/, '')
  if (path === h) return '~/'
  return path.startsWith(h + '/') ? '~' + path.slice(h.length) : path
}

// listedFolder is the folder whose subfolders to offer while a directory
// is typed: everything up to the last slash, when the path starts with ~/
// or /. Typing "~/Pro" lists ~/, and "~/Projects/" lists ~/Projects/.
export function listedFolder(typed: string): string | null {
  const t = typed.trim()
  if (!t.startsWith('~/') && !t.startsWith('/')) return null
  return t.slice(0, t.lastIndexOf('/') + 1)
}

// directoryChoices is what the directory field offers: the subfolders of
// the folder being typed, then the folders sessions and groups use, all
// written with ~/ under home, without repeats.
export function directoryChoices(known: string[], folder: string | null, subdirs: string[], home: string | undefined): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  const add = (d: string) => {
    const v = tilde(d, home)
    if (!seen.has(v)) {
      seen.add(v)
      out.push(v)
    }
  }
  if (folder !== null) for (const name of subdirs) add(folder + name)
  for (const d of known) add(d)
  return out
}

// spawnDefaults prefills the form from where it was opened: a project group
// gives its directory, an agent-manager group its path and directory.
export function spawnDefaults(project: Project | null, tool: string, worktree: boolean): SpawnRequest {
  const base: SpawnRequest = { name: '', tool, group: '', directory: '', worktree, prompt: '', model: '', effort: '' }
  if (!project) return base
  if (project.kind === 'group') return { ...base, group: project.name, directory: project.root ?? '' }
  return { ...base, directory: project.root ?? '' }
}

// resumeDefaults reopens a saved conversation where it was saved.
export function resumeDefaults(id: string, directory: string): SpawnRequest {
  return { name: '', tool: 'claude', group: '', directory, worktree: false, prompt: '', model: '', effort: '', resume: id }
}

// formProblem is the first thing the form must fix before it can submit.
export function formProblem(r: SpawnRequest): string | null {
  const d = r.directory.trim()
  if (!d) return 'Choose a directory.'
  if (r.source && !d.startsWith('/')) return `Use a full path inside ${r.source}, starting with /.`
  if (!d.startsWith('/') && !d.startsWith('~/')) return 'Use a full path, starting with / or ~/.'
  if (r.resume && r.worktree) return 'A resumed conversation runs in the directory it was saved in, not a new worktree.'
  if (r.resume && r.tool !== 'claude') return 'Only Claude Code conversations can be resumed.'
  if (/\s/.test(r.model.trim()) || /\s/.test(r.effort.trim())) return 'Model and effort are single words.'
  return null
}
