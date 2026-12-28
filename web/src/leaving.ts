/** Each asks before what was typed is lost, and says whether to go on. */
export const guards = new Set<() => boolean | Promise<boolean>>()

let going = false
/** Whether they have said yes, so that the browser need not ask as well. */
export const isGoing = () => going

/** Asks about anything not saved before the whole page goes. */
export async function mayLeave() {
  for (const ask of guards) if (!(await ask())) return false
  return true
}

export function leaveTo(address: string) {
  going = true
  location.assign(address)
}
