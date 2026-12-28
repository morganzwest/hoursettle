import { ref } from 'vue'
import { api } from '../api'
import type { PortalSession } from '../types'

// People at a client sign in here, apart from everyone who works for the
// company. See session.ts for those.

export const portal = ref<PortalSession | null>(null)

export async function loadPortal(again = false): Promise<PortalSession> {
  // The page on screen still needs the old one until the new one is here.
  if (again || !portal.value) portal.value = await api.get<PortalSession>('/portal/session')
  return portal.value
}

export async function leavePortal() {
  await api.post('/logout')
  // A full load clears everything the last person was looking at.
  location.assign('/portal/login')
}

/** Black or white, whichever is easier to read on a colour like #1d4ed8. */
export function inkOn(colour: string): string {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(colour.slice(i, i + 2), 16) / 255
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  }) as [number, number, number]
  const light = 0.2126 * r + 0.7152 * g + 0.0722 * b
  return 1.05 / (light + 0.05) >= (light + 0.05) / 0.05 ? '#ffffff' : '#000000'
}

/** Makes buttons the company's colour. */
export const brandStyle = (colour?: string): Record<string, string> =>
  colour ? { '--primary': colour, '--primary-foreground': inkOn(colour) } : {}
