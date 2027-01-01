// Stages of one interaction, for the measurement build only. A release never
// sets mark. Stages carry no values, so no name or path can get into them.
export type Stage = 'dispatch' | 'response' | 'commit'
export const trace: { mark?: (stage: Stage) => void } = {}
