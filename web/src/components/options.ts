/** A choice in a dropdown. */
export interface Option<T> {
  value: T
  label: string
  /** A second line under the label. */
  hint?: string
  disabled?: boolean
}

export const people = (users: { id: number; name: string }[]): Option<number>[] => users.map((u) => ({ value: u.id, label: u.name }))
