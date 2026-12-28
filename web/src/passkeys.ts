import { browserSupportsWebAuthn, startAuthentication, startRegistration, WebAuthnError } from '@simplewebauthn/browser'
import { api, ApiError } from './api'
import type { Session } from './types'

export const canUsePasskeys = browserSupportsWebAuthn()

/** Someone closing the browser's own prompt is not an error worth showing. */
async function ask<T>(prompt: () => Promise<T>): Promise<T | null> {
  try {
    return await prompt()
  } catch (e) {
    if (e instanceof Error && (e.name === 'NotAllowedError' || e.name === 'AbortError')) return null
    if (e instanceof WebAuthnError && e.code === 'ERROR_AUTHENTICATOR_PREVIOUSLY_REGISTERED') throw new ApiError(0, 'This device already has a passkey for your account.')
    throw e
  }
}

/** Signs in with a passkey. Returns null if the prompt was closed. */
export async function passkeySignIn(): Promise<Session | null> {
  const optionsJSON = await api.post<Parameters<typeof startAuthentication>[0]['optionsJSON']>('/login/passkey')
  const response = await ask(() => startAuthentication({ optionsJSON }))
  return response && api.post<Session>('/login/passkey/finish', { response })
}

/** Adds a passkey to the signed-in account. Returns false if the prompt was closed. */
export async function addPasskey(name: string): Promise<boolean> {
  const optionsJSON = await api.post<Parameters<typeof startRegistration>[0]['optionsJSON']>('/account/passkeys')
  const response = await ask(() => startRegistration({ optionsJSON }))
  if (response) await api.post('/account/passkeys/finish', { name, response })
  return !!response
}
