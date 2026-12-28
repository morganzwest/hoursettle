/** Something above the list of invoices that needs a person, or a look. */
export interface Notice {
  key: string
  /** The lower, the higher up it goes. */
  rank: number
  text: string
  bad?: boolean
  /** Invoices it is about, to link to. */
  links?: { id: number; number: number }[]
  /** What its button says, and does. */
  label?: string
  to?: string
  act?: () => unknown
}
export const failedToLoad = (key: string, what: string, act: () => unknown): Notice => ({ key, rank: 9, text: `${what} could not be loaded.`, bad: true, label: 'Try again', act })
