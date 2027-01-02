import { count, files } from './state.ts'
import type { Ability, Counts, Progress, Recent } from './state.ts'

// Words for what the engine reports about an analysis. Nothing is judged here,
// and nothing is made up: what the engine doesn't know isn't shown.

export const steps: Record<string, string> = {
  analyze: 'Read the files',
  relate: 'Find related files',
  combine: 'Use related files for names',
  collect: 'Suggest collections',
}

const stages: Record<string, string> = {
  list: 'Finding the files',
  compare: 'Looking for equal files',
  open: 'Recognising formats and reading text and metadata',
  measure: 'Measuring pictures',
  label: 'Labelling pictures with a local model',
  read: 'Recognising text in pictures and scans',
  'read-again': 'Reading unclear text once more',
  describe: 'Describing pictures with a local model',
  recover: 'Looking for readable parts of damaged files',
  hash: 'Calculating checksums',
  inspect: 'Looking inside documents and archives',
  beginnings: 'Comparing the beginnings of files',
  texts: 'Preparing texts for comparison',
  pictures: 'Preparing pictures for comparison',
  looks: 'Comparing pictures',
  verify: 'Checking that the files are unchanged',
}
export const stage = (s: string) => stages[s] ?? 'Comparing files'

export const over = (p: Progress) => p.Over

// The heading, and what a screen reader is told when it changes.
export function standing(p: Progress): string {
  switch (p.State) {
    case 'pending':
      return 'Getting ready'
    case 'running':
      return 'Analysis is running'
    case 'cancelling':
      return p.Saving ? 'Stopping: saving what is finished' : 'Stopping: waiting for work that has begun'
    case 'completed':
      return 'Analysis complete'
    case 'completed-with-warnings':
      return 'Analysis finished, with gaps'
    case 'cancelled':
      return 'Analysis stopped before its end'
    case 'interrupted':
      return 'Analysis was interrupted'
    case 'failed':
      return 'Analysis failed'
  }
  return 'Unknown state'
}

// How far the present stage is. No share of the whole, as later stages find
// their work only then.
export function far(p: Progress): string {
  if (p.Stage === 'list') return p.Done ? `${files(p.Done)} found so far` : 'Looking for files'
  if (!p.Total) return ''
  const total = p.Stage === 'looks' ? `${count(p.Total)} found so far` : count(p.Total)
  return `${count(p.Done)} of ${total}`
}

export function time(seconds: number): string {
  if (seconds < 60) return `${seconds} s`
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min ${seconds % 60} s`
  return `${Math.floor(seconds / 3600)} h ${Math.floor((seconds % 3600) / 60)} min`
}
// An estimate is rounded, so that it doesn't look exact.
export function about(seconds: number): string {
  if (seconds < 60) return 'less than a minute'
  if (seconds < 90 * 60) return `about ${files(Math.round(seconds / 60), 'minute')}`
  return `about ${files(Math.round(seconds / 3600), 'hour')}`
}

export function read(c: Counts): string[] {
  const out = [`${files(c.found)} found`, `${count(c.opened)} read`]
  if (c.leftOut) out.push(`${count(c.leftOut)} left alone: links, special files, or only in a cloud`)
  if (c.failed) out.push(`${count(c.failed)} with errors while they were read`)
  return out
}

export const abilities: Record<string, { title: string; about: string }> = {
  names: { title: 'Recognise files and propose names', about: 'From their contents, whatever their present name or extension says.' },
  text: { title: 'Read stored text and metadata', about: 'In documents, web pages, pictures, sound and video.' },
  copies: { title: 'Find exact duplicates', about: 'By checksums of all bytes.' },
  related: { title: 'Find related files', about: 'Texts in other formats, damaged copies, parts and attachments.' },
  versions: { title: 'Find versions of a document', about: 'And their order, if the documents state it.' },
  collections: { title: 'Suggest collections', about: 'Groups of files that belong together, for you to judge.' },
  pictures: { title: 'Compare pictures', about: 'Finds one picture saved again, resized or cropped. Takes longer with many pictures.' },
  ocr: {
    title: 'Recognise text in pictures and scans',
    about: 'Helps with photographed letters, screenshots and scanned PDFs. Recognised text can be wrong, so names from it are for review. Slow: often seconds for each page.',
  },
  pages: { title: 'Read pages of scanned PDFs', about: 'Needed to recognise text in PDFs that hold only pictures of pages.' },
  labels: { title: 'Label what pictures show', about: 'A small model on this computer suggests words such as “castle”. It can be wrong, and needs its model files.' },
  describe: {
    title: 'Describe pictures with a larger model',
    about: 'A model on this computer describes pictures that nothing else could name. By far the slowest, needs much memory, and can be wrong.',
  },
  recover: { title: 'Look for readable parts of damaged files', about: 'Reads what is left in damaged PDF and Office files. Fragments are never complete documents. Healthy files gain nothing.' },
  transactions: { title: 'Group papers about one transaction', about: 'Experimental. It did not meet the target for reliability, so expect wrong groups.' },
  identifying: { title: 'Use identifying details in names', about: 'Experimental. Names may then hold people, firms or numbers found in the files.' },
}
// What the engine calls them in reasons such as “turned off”.
export const chosen = ['pictures', 'ocr', 'labels', 'describe', 'recover'] as const

// Standing of an ability, in words that don't rest on colour.
export function ready(a: Ability): string {
  if (a.standing === 'missing') return 'Needs a program that is not installed'
  if (a.standing === 'model') return 'Needs model files that are not installed'
  if (a.depth) return 'Not with the thoroughness “Fast”'
  return a.on ? 'On' : 'Available, off'
}

// What going on spares. Measured: without the slow parts it takes about as long
// as a new analysis, as every file is opened again.
const slow = ['ocr', 'labels', 'describe']
export function spares(all: Ability[]): string {
  const some = all.filter((a) => a.on && slow.includes(a.id)).map((a) => abilities[a.id].title.toLowerCase())
  return some.length
    ? `All files are opened again, to see whether they changed. For those that didn’t, this isn’t done again where it was finished: ${some.join(', ')}.`
    : 'All files are opened again, to see whether they changed. With these settings little of the work can be kept, so it takes about as long as a new analysis.'
}

export function past(r: Recent): string {
  if (r.Away) return 'In a folder on another computer. It is looked at when you open it.'
  if (r.Here) return 'This window is working on it.'
  if (r.problem) return r.problem
  switch (r.state) {
    case 'completed':
      return 'Complete'
    case 'completed-with-warnings':
      return 'Finished, with gaps that its overview lists'
    case 'cancelled':
      return 'Stopped before its end'
    case 'interrupted':
      return 'Interrupted: the program ended before the analysis did'
    case 'failed':
      return 'Failed before its end'
    case 'pending':
    case 'running':
    case 'cancelling':
      return 'Another window is working on it'
  }
  return 'Made by another program'
}

// Errors of the bridge are sentences for a person. Anything else might hold a
// path and stays hidden.
export function words(reason: unknown): string {
  const s = (reason instanceof Error ? reason.message : String(reason)).replace(/^Error: /, '')
  return /^[A-Z][^/\\\n]{5,300}\.$/.test(s) ? s : 'This did not work. Try again, or restart File review.'
}
