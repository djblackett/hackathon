import type {
  FileQuery,
  FileRow,
  Page as EnginePage,
  Sort,
} from '../bindings/internal/engine/models'
import type { Summary, Evidence } from '../bindings/desktop/bridge/models'

export type { Summary, Evidence, FileRow }
export type Page = EnginePage<FileRow>
export type Query = FileQuery
export interface Adapter {
  open(): Promise<Summary | null>
  close(): Promise<void>
  files(session: number, q: Query): Promise<Page>
  inspect(session: number, id: string): Promise<Evidence>
}

// Each view owns a lane. Invalidate synchronously on input, including during debounce.
export class Latest {
  private version = 0
  invalidate() {
    this.version++
  }
  async run<T>(request: () => Promise<T>, accept: (value: T) => void, fail: () => void) {
    const version = ++this.version
    try {
      const value = await request()
      if (version === this.version) accept(value)
    } catch {
      if (version === this.version) fail()
    }
  }
}
export const filters = {
  'All files': {},
  'Damage reported': { damaged: true },
  'Incomplete reading': { notRead: true },
  'No proposal': { named: false },
  'With copies': { copied: true },
}
export const pageSize = 50
export const initial = {
  text: '',
  filter: 'All files' as keyof typeof filters,
  sort: 'path' as Sort,
  descending: false,
  offset: 0,
}
export function query({ filter, ...rest }: typeof initial): Query {
  return { ...rest, ...filters[filter], limit: pageSize }
}

export function safe(s: string) {
  return s.replace(
    /[\x00-\x1f\x7f-\x9f\u061c\u200b-\u200f\u202a-\u202e\u2066-\u2069]/gu,
    (c) => '[U+' + c.charCodeAt(0).toString(16).padStart(4, '0') + ']',
  )
}
