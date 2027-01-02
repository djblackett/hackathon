import type {
  Ability,
  CollectionDetail,
  CollectionQuery,
  CollectionRow,
  CopyGroup,
  CopyQuery,
  CopyRow,
  FamilyDetail,
  FamilyQuery,
  FamilyRow,
  FileQuery,
  FileRow,
  Image,
  Kin,
  LinkDetail,
  LinkMember,
  LinkRow,
  MemberRow,
  OpenRow,
  Overview,
  Text,
  Page as EnginePage,
  Sort,
  StepRow,
  VersionRow,
  Window,
} from '../bindings/internal/engine/models'
import type { Status as Containment } from '../bindings/internal/contain/models'
import type { Counts } from '../bindings/internal/app/models'
import type { Counted, Evidence, GoingOn, Home, Interface, Offer, Preflight, Progress, Recent, Selection, Settings, Summary, ViewStyle } from '../bindings/desktop/bridge/models'

export type {
  Ability,
  Counted,
  Counts,
  GoingOn,
  Home,
  Interface,
  ViewStyle,
  Preflight,
  Progress,
  Recent,
  Selection,
  Settings,
  CollectionDetail,
  CollectionQuery,
  CollectionRow,
  Containment,
  CopyGroup,
  CopyRow,
  Evidence,
  FamilyDetail,
  FamilyQuery,
  FamilyRow,
  FileRow,
  Image,
  Kin,
  LinkDetail,
  LinkMember,
  LinkRow,
  MemberRow,
  Offer,
  OpenRow,
  Overview,
  Sort,
  StepRow,
  Summary,
  Text,
  VersionRow,
  Window,
}
export type Page<T = FileRow> = EnginePage<T>
export type Query = FileQuery
// Choosing folders, and the analysis of them. No call names a path to open.
export interface Desk {
  home(): Promise<Home>
  openKnown(id: number, part: boolean): Promise<Summary | null>
  forget(id: number): Promise<void>
  sameFolders(id: number): Promise<Selection | null>
  lookAt(id: number): Promise<GoingOn>
  goOn(id: number, trusted: boolean): Promise<Progress>
  selection(): Promise<Selection>
  keepInterface(i: Interface): Promise<Interface>
  resetInterface(): Promise<Interface>
  chooseDemo(): Promise<Selection | null>
  chooseSource(add: boolean): Promise<Selection | null>
  remove(place: number, path: string): Promise<Selection>
  choosePlace(): Promise<Selection | null>
  usualPlace(): Promise<Selection>
  abilities(s: Settings): Promise<Ability[] | null>
  check(s: Settings): Promise<Preflight>
  count(): Promise<Counted>
  counting(id: number): Promise<Counted>
  stopCounting(id: number): Promise<void>
  begin(s: Settings, trusted: boolean): Promise<Progress>
  progress(id: number): Promise<Progress>
  doing(id: number): Promise<Ability[] | null>
  stop(id: number): Promise<void>
  results(id: number): Promise<Summary | null>
  answerClosing(stop: boolean): Promise<void>
}
export interface Adapter {
  open(): Promise<Summary | null>
  close(): Promise<void>
  desk: Desk
  files(session: number, q: Query): Promise<Page>
  inspect(session: number, id: string): Promise<Evidence>
  duplicates(session: number, q: CopyQuery): Promise<Page<CopyRow>>
  copies(session: number, id: string, w: Window): Promise<CopyGroup>
  related(session: number, id: string, kin: Kin, w: Window): Promise<Page<LinkRow>>
  link(session: number, id: string, w: Window): Promise<LinkDetail>
  overview(session: number): Promise<Overview>
  families(session: number, q: FamilyQuery): Promise<Page<FamilyRow>>
  family(session: number, id: string, w: Window): Promise<FamilyDetail>
  steps(session: number, id: string, w: Window): Promise<Page<StepRow>>
  collections(session: number, q: CollectionQuery, w: Window): Promise<Page<CollectionRow>>
  collection(session: number, id: string, w: Window): Promise<CollectionDetail>
  picture(session: number, number: number, id: string): Promise<Image>
  thumbnail(session: number, number: number, id: string): Promise<Image>
  page(session: number, number: number, id: string, page: number): Promise<Image>
  text(session: number, number: number, id: string): Promise<Text>
  stopPreview(number: number): Promise<void>
  containment(): Promise<Containment>
}

// What a person is told about the process that a preview is made in. Nothing here
// may promise more than was tested, see docs/m8e2.md.
export function restricted(c: Containment): { warn: boolean; text: string } {
  if (!c.requested) return { warn: false, text: 'Made by a separate process with your permissions, not contained.' }
  if (!c.ready)
    return { warn: true, text: 'Contained mode is on, but the restricted reader can’t start, so previews are off: ' + (c.why || 'unknown reason') + '.' }
  const open = (c.workers ?? []).filter((w) => !w.contained)
  return {
    warn: false,
    text:
      'Contained mode is on: made by restricted processes.' +
      (open.length ? ' Not available: ' + open.map((w) => `${w.name} (${w.why})`).join('; ') + '.' : ''),
  }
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
// ---- what each view is asked for

// The choices of the file table, in groups. needs names the report without
// which a choice has no answer.
type Choice = { query: { [k in keyof Query]?: boolean | string[] }; group?: string; needs?: 'related' | 'collections' }
export const filters = {
  'All files': { query: {} },
  'Named from own evidence': { query: { named: true, borrowed: false }, group: 'Names' },
  'Named from a related file': { query: { borrowed: true }, group: 'Names' },
  'No proposed name': { query: { named: false }, group: 'Names' },
  'Needs review': { query: { review: ['check'] }, group: 'Names' },
  'Needs a quick check': { query: { review: ['confirm'] }, group: 'Names' },
  'Damage reported': { query: { damaged: true }, group: 'Reading' },
  'Incomplete reading': { query: { notRead: true }, group: 'Reading' },
  'Could not be processed': { query: { findings: ['unreadable'] }, group: 'Reading' },
  'Not reached': { query: { findings: ['not-examined'] }, group: 'Reading' },
  'With copies': { query: { copied: true }, group: 'Related files' },
  'With relations': { query: { related: true }, group: 'Related files', needs: 'related' },
  'With versions': { query: { versioned: true }, group: 'Related files', needs: 'related' },
  'In several collections': { query: { several: true }, group: 'Collections', needs: 'collections' },
  'In no collection': { query: { collected: false }, group: 'Collections', needs: 'collections' },
  'Fits several groups': { query: { unsettled: true }, group: 'Collections', needs: 'collections' },
} satisfies Record<string, Choice>
export type Filter = keyof typeof filters

export const pageSize = 50
// Only narrows a list to what was chosen elsewhere, such as the members of a
// collection. It is always shown and can be removed.
export interface Only {
  label: string
  query: Partial<Query>
}
export const initial = {
  text: '',
  filter: 'All files' as Filter,
  only: undefined as Only | undefined,
  sort: 'path' as Sort,
  descending: false,
  offset: 0,
}
export function query({ filter, only, ...rest }: typeof initial): Query {
  return { ...rest, ...(filters[filter].query as Partial<Query>), ...only?.query, limit: pageSize }
}

export const orders = {
  'All families': {},
  'Complete order': { orders: ['complete'] },
  'Partial order': { orders: ['partial'] },
  'No stated order': { orders: ['none'] },
  'Contradictory statements': { contradictory: true },
} as const
export const initialVersions = {
  text: '',
  filter: 'All families' as keyof typeof orders,
  sort: 'strength' as Sort,
  descending: true,
  offset: 0,
}
export function familyQuery({ filter, ...rest }: typeof initialVersions): FamilyQuery {
  return { ...rest, ...(orders[filter] as Partial<FamilyQuery>), limit: pageSize }
}

export const initialCopies = { text: '', sort: 'extra' as Sort, descending: true, offset: 0 }
export const copyQuery = (q: typeof initialCopies): CopyQuery => ({ ...q, limit: pageSize })

// Kinds of collections in the order of the report. Two of them are what other
// views show, with more about them.
export const kinds: Record<string, string> = {
  manual: 'Grouped by a person',
  'stated-project': 'Same project number',
  transaction: 'Same transaction',
  versions: 'Versions',
  renditions: 'Forms of one document',
  damaged: 'Damaged copies',
  'damaged-siblings': 'Damaged, common source',
  pictures: 'Variants of one image',
  embedded: 'File and its contents',
  references: 'References to a document',
  'equal-text': 'Identical text',
  'equal-pictures': 'Identical pixels',
  'equal-files': 'Identical files',
}
export const elsewhere = ['equal-files', 'versions']
export const own = 'Not shown in other tabs'
export const doubts = {
  'All collections': {},
  'With doubts': { doubtful: true },
  'Overlapping others': { overlapping: true },
  Untitled: { named: false },
  Unreviewed: { state: 'open' },
  Accepted: { state: 'accepted' },
  Rejected: { state: 'rejected' },
} as const
export const initialCollections = {
  text: '',
  kind: own, // or a kind, or '' for all
  filter: 'All collections' as keyof typeof doubts,
  sort: 'strength' as Sort, // the strongest evidence first
  descending: true,
  offset: 0,
}
export function collectionQuery({ kind, filter, offset, ...rest }: typeof initialCollections): [CollectionQuery, Window] {
  const some = kind === own ? Object.keys(kinds).filter((k) => !elsewhere.includes(k)) : kind ? [kind] : []
  return [
    { ...rest, anywhere: true, kinds: some as CollectionQuery['kinds'], ...(doubts[filter] as Partial<CollectionQuery>) },
    { offset, limit: pageSize },
  ]
}

// ---- views, and the way back between them

export const views = {
  overview: 'Overview',
  files: 'Files',
  duplicates: 'Exact duplicates',
  versions: 'Versions',
  collections: 'Collections',
} as const
export type View = keyof typeof views

// What a person left in a view: the question, what was opened beside the
// table, and how far it was scrolled. Keep asks to scroll there again.
export interface Slot<Q> {
  q: Q
  trail: Place[]
  top: number
  keep?: boolean
}
const slot = <Q>(q: Q): Slot<Q> => ({ q, trail: [], top: 0 })
// What each list starts with: the usual question in the order that the person
// chose last. Searches and filters start empty, as they could hide files.
export function starting(look?: Interface) {
  const by = (view: View) => {
    const v = look?.views?.[view]
    return v?.sort ? { sort: v.sort as Sort, descending: !!v.descending } : {}
  }
  return {
    files: { ...initial, ...by('files') },
    duplicates: { ...initialCopies, ...by('duplicates') },
    versions: { ...initialVersions, ...by('versions') },
    collections: { ...initialCollections, ...by('collections'), kind: look?.views?.collections?.everything ? '' : own },
  }
}
export type Starts = ReturnType<typeof starting>
export const slots = (starts: Starts = starting()) => ({
  files: slot(starts.files),
  duplicates: slot(starts.duplicates),
  versions: slot(starts.versions),
  collections: slot(starts.collections),
})
export type Slots = ReturnType<typeof slots>
// Lists in another order begin at their first page.
export function reordered(s: Slots, starts: Starts): Slots {
  const by = <Q extends { sort: Sort; descending: boolean; offset: number }>(x: Slot<Q>, { sort, descending }: Q): Slot<Q> => ({
    ...x,
    q: { ...x.q, sort, descending, offset: 0 },
  })
  return {
    files: by(s.files, starts.files),
    duplicates: by(s.duplicates, starts.duplicates),
    versions: by(s.versions, starts.versions),
    collections: by(s.collections, starts.collections),
  }
}

// A step from one view to another. Before is set if the step changed what the
// other view showed, so that going back can undo it.
export interface Step {
  view: View
  before?: Partial<Slots>
}
export interface Trip {
  view: View
  slots: Slots
  steps: Step[]
}
export type Patch = {
  files?: Partial<typeof initial>
  duplicates?: Partial<typeof initialCopies>
  versions?: Partial<typeof initialVersions>
  collections?: Partial<typeof initialCollections>
}
export function visit(t: Trip, view: View, patch?: Patch[keyof Patch], starts: Starts = starting()): Trip {
  if (view === t.view && !patch) return t
  const step: Step = { view: t.view }
  let next = t.slots
  if (patch && view !== 'overview') {
    step.before = { [view]: t.slots[view] }
    next = { ...next, [view]: slot({ ...starts[view], ...patch }) }
  }
  return { view, slots: next, steps: [...t.steps, step].slice(-mostPlaces) }
}
export function leave(t: Trip): Trip {
  const step = t.steps.at(-1)
  if (!step) return t
  const before = Object.entries(step.before ?? {}).map(([k, x]) => [k, { ...x, keep: true }])
  return { view: step.view, slots: { ...t.slots, ...Object.fromEntries(before) }, steps: t.steps.slice(0, -1) }
}

// Sizes of the text, as browsers offer them. Undefined for another key.
export const zooms = [0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3]
export function zoom(now: number, key: string): number | undefined {
  if (key === '0') return 1
  if (key === '+' || key === '=') return zooms.find((z) => z > now) ?? now
  if (key === '-' || key === '_') return zooms.filter((z) => z < now).at(-1) ?? now
}

// The last part of a path of either system.
export const short = (path: string) => path.split(/[\\/]/).filter(Boolean).at(-1) ?? path

// A path for reading: the folder inside what was analysed, and the name. The
// full path stays one step away. Without roots the folder is told in full.
export function where(path: string, roots?: string[] | null): { folder: string; name: string } {
  const at = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'))
  const name = path.slice(at + 1)
  let folder = path.slice(0, at + 1)
  for (const r of roots ?? []) {
    const root = r.replace(/[\\/]+$/, '')
    if (root && folder.startsWith(root) && /[\\/]/.test(folder[root.length] ?? '')) {
      folder = folder.slice(root.length + 1)
      if (roots!.length > 1) folder = short(root) + path[root.length] + folder
      break
    }
  }
  return { folder, name }
}
export const inside = (path: string, roots?: string[] | null) => {
  const { folder, name } = where(path, roots)
  return folder + name
}

const formats: Record<string, string> = {
  'application/pdf': 'PDF',
  'application/vnd.openxmlformats-officedocument.wordprocessingml.document': 'Word document',
  'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet': 'Excel workbook',
  'application/vnd.openxmlformats-officedocument.presentationml.presentation': 'PowerPoint slides',
  'application/vnd.oasis.opendocument.text': 'OpenDocument text',
  'application/msword': 'Word document (old)',
  'text/plain': 'Text',
  'text/html': 'Web page',
  'text/csv': 'CSV table',
  'text/markdown': 'Markdown',
  'application/json': 'JSON',
  'application/xml': 'XML',
  'application/zip': 'ZIP archive',
  'application/octet-stream': 'Unknown',
  '': 'Unknown',
}
// A short word for a format that the analysis recognised. Others are shown as
// they are.
export function format(mime = '') {
  const known = formats[mime]
  if (known) return known
  const [, kind, sub] = /^(image|audio|video)\/([a-z0-9.+-]{1,20})$/.exec(mime) ?? []
  return kind ? `${sub.replace(/^x-/, '').toUpperCase()} ${kind}` : safe(mime)
}

// What a name rests on, as far as the report says.
export const bases: Record<string, string> = {
  file: 'Text or metadata in the file',
  labels: 'Labels by a local picture model',
  model: 'Description by a local model',
}
// How much a person should look at a name before they use it.
export const cares: Record<string, string> = { confirm: 'Quick check', check: 'Needs review', none: '' }
export const findings: Record<string, string> = {
  informative: 'One good name',
  generic: 'Only a generic name',
  ambiguous: 'Several names or weak evidence',
  'no-candidate': 'No name found yet',
  unidentifiable: 'Nothing to name it by',
  unreadable: 'Could not be processed',
  'not-examined': 'Not reached',
}

export const range = (p: Page<unknown>) => `${p.offset + 1}–${p.offset + (p.items?.length ?? 0)} of ${p.total}`
export const count = (n: number) => n.toLocaleString('en')
export const files = (n: number, what = 'file', many = what + 's') => `${count(n)} ${n === 1 ? what : many}`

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
  kind: 'file' | 'link' | 'copies' | 'family' | 'collection'
  id: string
  name: string // for the button that leads back
  from?: string // the file that led to a link
  offsets: Record<string, number> // of its lists
  focus?: string // data-key of the control that was used last
  folds?: Record<string, boolean> // parts that a person opened or closed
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
  copy: { title: 'Probable copies', about: 'Both may hold one thing, whole or in part. The bytes differ.' },
  part: { title: 'Contained or embedded', about: 'One was found in the other.' },
  similar: { title: 'Similar', about: 'Much in common, and nothing settles why.' },
  related: { title: 'Versions and references', about: 'Versions, references, and what files say about others.' },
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
