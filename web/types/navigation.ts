export type StudioSymbol =
  | 'search'
  | 'panel'
  | 'plus'
  | 'down'
  | 'right'
  | 'updown'
  | 'select'
  | 'overview'
  | 'sites'
  | 'layers'
  | 'configuration'
  | 'workspaces'
  | 'folder'
  | 'activity'
  | 'system'
  | 'getting'
  | 'local'
  | 'terminal'
  | 'settings'
  | 'sun'
  | 'moon'
  | 'close'

export interface NavigationItem {
  label: string
  to: string
  icon: StudioSymbol
  count?: number | undefined
}

export interface SiteLink {
  label: string
  to: string
  mark: number
  status: 'Running' | 'Idle' | 'Unknown'
  port?: number | undefined
}
