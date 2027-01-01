import type {
  CopyGroup,
  CopyRow,
  FileQuery,
  FileRow,
  Kin,
  LinkDetail,
  LinkMember,
  LinkRow,
  Page as EnginePage,
  Sort,
  Window,
} from '../bindings/internal/engine/models'
import type { Evidence, Offer, Summary } from '../bindings/desktop/bridge/models'

export type { CopyGroup, CopyRow, Evidence, FileRow, Kin, LinkDetail, LinkMember, LinkRow, Offer, Summary, Window }
export type Page<T = FileRow> = EnginePage<T>
export type Query = FileQuery
export interface Adapter {
  open(): Promise<Summary | null>
  close(): Promise<void>
  files(session: number, q: Query): Promise<Page>
  inspect(session: number, id: string): Promise<Evidence>
  duplicates(session: number, w: Window): Promise<Page<CopyRow>>
  copies(session: number, id: string, w: Window): Promise<CopyGroup>
  related(session: number, id: string, kin: Kin, w: Window): Promise<Page<LinkRow>>
  link(session: number, id: string, w: Window): Promise<LinkDetail>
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

// Where the page with a result starts. Results are counted from 1, as shown.
export function pageOf(result: number, total: number, size: number) {
  const n = Math.min(Math.max(1, Math.trunc(result) || 1), Math.max(1, total))
  return { offset: Math.floor((n - 1) / size) * size, row: (n - 1) % size }
}

export function size(bytes: number) {
  const units = ['bytes', 'KB', 'MB', 'GB', 'TB']
  let n = bytes
  let u = 0
  for (; n >= 1000 && u < units.length - 1; u++) n /= 1000
  return (u ? n.toFixed(n < 10 ? 1 : 0) : n) + ' ' + units[u]
}

// A place in the details pane. What a person left there is kept, so that going
// back shows it again.
export interface Place {
  kind: 'file' | 'link' | 'copies'
  id: string
  name: string // for the button that leads back
  from?: string // the file that led to a link
  offsets: Record<string, number> // of its lists
  focus?: string // data-key of the control that was used last
}
export const place = (kind: Place['kind'], id: string, name: string, from?: string): Place => ({
  kind,
  id,
  name,
  from,
  offsets: {},
})

// Reports can lead around in circles for ever. Nobody goes back this far.
const mostPlaces = 50
export const go = (trail: Place[], next: Place) => [...trail, next].slice(-mostPlaces)
export const back = (trail: Place[]) => trail.slice(0, -1)

export const kins: Record<Exclude<Kin, ''>, { title: string; about: string }> = {
  equal: { title: 'Exact duplicates', about: 'Every byte is the same.' },
  copy: {
    title: 'Probable copies',
    about: 'Something suggests that both hold one thing, whole or in part. The bytes differ.',
  },
  part: { title: 'Contained or embedded', about: 'One file, or what is in it, was found in the other.' },
  similar: { title: 'Similar', about: 'Much is the same, and nothing settles why.' },
  related: {
    title: 'Versions and related content',
    about: 'Versions of one document, references, and what files say about others.',
  },
}

// What a relation says of the file that is looked at, by its role there, and of
// the other. Types that came later are shown as they are.
const words: Record<string, [from: string, to: string]> = {
  'prefix-of': ['is the beginning of', 'begins with'],
  'padded-prefix-of': ['is, without zeros at its end, the beginning of', 'begins with the contents of'],
  holds: ['contains', 'is contained in'],
  lists: ['lists the checksum of', 'has its checksum listed in'],
  describes: ['is stored metadata about', 'is described by'],
  'preview-of': ['is a preview of', 'has a preview in'],
  'derived-from': ['says it was made from', 'is named as the source of'],
  mentions: ['mentions', 'is mentioned in'],
  'refers-to': ['refers to an id of', 'states an id that is used in'],
  'says-it-replaces': ['says that it replaces', 'is said to be replaced by'],
  'says-it-amends': ['says that it changes', 'is said to be changed by'],
  'text-within': ['has most of its text in', 'holds most of the text of'],
  'pages-of': ['has pages that are all in', 'holds all pages of'],
  'shows-part-of': ['shows a part of', 'is shown in part by'],
  'overlaps-text': ['shares much text with', 'shares much text with'],
  'shares-passage': ['shares a passage with', 'shares a passage with'],
  'shares-segments': ['shares parts of its bytes with', 'shares parts of its bytes with'],
  'looks-like': ['looks like', 'looks like'],
  'same-pixels': ['shows exactly the same pixels as', 'shows exactly the same pixels as'],
  'same-text': ['has the same text as', 'has the same text as'],
  'same-content': ['has the same bytes as', 'has the same bytes as'],
  'same-template': ['is filled in like', 'is filled in like'],
  versions: ['belongs to a family of versions with', 'belongs to a family of versions with'],
  'shares-id': ['states an id that is also in', 'states an id that is also in'],
}
export function phrase(type: string, role: string) {
  const w = words[type]
  if (!w) return 'has the relation “' + safe(type) + '” with'
  if (role === 'candidate') return 'is one of several files that fit: it ' + w[1]
  return w[role === 'to' ? 1 : 0]
}

const readings: Record<string, string> = {
  'cut-off': 'a copy that was cut off',
  'damaged-copy': 'a damaged copy',
  fragment: 'a fragment of it',
  'common-source': 'two damaged copies of a third file',
  related: 'some connection',
  converted: 'the same document in another format',
  revised: 'another version',
  versions: 'versions of one document',
  extracted: 'pages taken from it',
  'part-of': 'a part or an earlier draft',
  'picture-of': 'a picture of a page',
  'same-template': 'forms of one kind',
  quotation: 'a common quotation or clause',
  'other-document': 'two different documents',
  unclear: 'more than one explanation',
  'same-transaction': 'papers about one transaction',
  'saved-again': 'one picture saved again',
  'same-page': 'the same page',
  'damaged-picture': 'a damaged copy of the picture',
  cropped: 'a part cut out of the picture',
  'separate-shots': 'separate photographs',
  'same-layout': 'pages of one layout',
  'one-place': 'pictures that differ in one place',
  changed: 'a changed picture',
  variant: 'a variant in other colours',
}
export const reading = (what: string) => readings[what] ?? '“' + safe(what) + '”'
