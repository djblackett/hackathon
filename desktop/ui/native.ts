import type { Adapter } from './state.ts'

// Keep the native runtime out of presentation and test code.
export async function native(): Promise<Adapter> {
  const service = await import('../bindings/desktop/bridge/review')
  return {
    open: service.Open,
    close: service.Close,
    files: service.Files,
    inspect: service.Inspect,
    duplicates: service.Duplicates,
    copies: service.Copies,
    related: service.Related,
    link: service.Link,
    overview: service.Overview,
    families: service.Families,
    family: service.Family,
    steps: service.FamilySteps,
    collections: service.Collections,
    collection: service.Collection,
    picture: service.Picture,
    page: service.Page,
    text: service.Text,
    stopPreview: service.StopPreview,
    containment: service.Containment,
  }
}
