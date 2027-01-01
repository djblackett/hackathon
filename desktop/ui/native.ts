import type { Adapter } from './state.ts'

// Keep the native runtime out of presentation and test code.
export async function native(): Promise<Adapter> {
  const service = await import('../bindings/desktop/bridge/review')
  const desk = await import('../bindings/desktop/bridge/desk')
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
    desk: {
      home: desk.Home,
      openKnown: desk.OpenKnown,
      forget: desk.Forget,
      sameFolders: desk.SameFolders,
      lookAt: desk.LookAtKnown,
      goOn: desk.GoOn,
      selection: desk.Selection,
      chooseSource: desk.ChooseSource,
      remove: desk.Remove,
      choosePlace: desk.ChoosePlace,
      usualPlace: desk.UsualPlace,
      abilities: desk.Abilities,
      check: desk.Check,
      count: desk.Count,
      counting: desk.Counting,
      stopCounting: desk.StopCounting,
      begin: desk.Begin,
      progress: desk.Progress,
      doing: desk.Doing,
      stop: desk.Stop,
      results: desk.Results,
      answerClosing: desk.AnswerClosing,
    },
  }
}
