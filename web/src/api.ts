import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'

/** A refusal from the server, with a message written for the reader. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code = '',
  ) {
    super(message)
  }
}

/** Set when a change needs a fresh sign-in. The app then offers one. */
export const needsSignIn = ref(false)

let signedOut = () => {}
/** Sets what happens when the server says nobody is signed in. */
export const onSignedOut = (handler: () => void) => (signedOut = handler)

async function request(method: string, path: string, body?: unknown): Promise<Response> {
  const file = body instanceof Blob
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method,
      headers: body === undefined || file ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : file ? body : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'Hoursettle could not be reached. Check your connection, then try again.')
  }
  if (res.ok) return res
  const data = await res.json().catch(() => null)
  if (res.status === 401) signedOut()
  throw new ApiError(res.status, data?.error ?? 'Something went wrong. Try again.', data?.code)
}

async function send<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await request(method, path, body)
  return res.status === 204 ? (undefined as T) : await res.json().catch(() => null)
}

export const api = {
  get: <T>(path: string) => send<T>('GET', path),
  post: <T = void>(path: string, body?: unknown) => send<T>('POST', path, body),
  put: <T = void>(path: string, body: unknown) => send<T>('PUT', path, body),
  upload: (path: string, file: Blob) => send<void>('PUT', path, file),
  delete: (path: string) => send<void>('DELETE', path),
  /** For an answer that is a file, to be saved. */
  file: async (path: string, body: unknown) => (await request('POST', path, body)).blob(),
}

export const message = (e: unknown) => {
  if (e instanceof ApiError) {
    if (e.code === 'recent') needsSignIn.value = true
    return e.message
  }
  console.error(e)
  return 'Something went wrong. Reload the page, then try again.'
}

/** Runs actions one at a time, keeping the last error to show beside them. */
export function useAction() {
  const busy = ref(false)
  const error = ref('')
  async function run(action: () => Promise<unknown>): Promise<boolean> {
    if (busy.value) return false
    busy.value = true
    error.value = ''
    try {
      await action()
      return true
    } catch (e) {
      error.value = message(e)
      return false
    } finally {
      busy.value = false
    }
  }
  return { busy, error, run }
}

/** Loads data straight away. If called again, only the latest answer counts. */
export function useLoad<T>(load: () => Promise<T>) {
  const data = ref(null) as Ref<T | null>
  const error = ref('')
  let latest = 0
  async function reload() {
    const mine = ++latest
    try {
      const result = await load()
      if (mine !== latest) return
      data.value = result
      error.value = ''
    } catch (e) {
      if (mine === latest) error.value = message(e)
    }
  }
  void reload()
  return { data, error, reload }
}

/**
 * Loads what was chosen, such as a month, and loads again when that changes.
 * Until the next answer comes, or if none does, `data` is still for the choice
 * in `shown`. So name what is on the page by `shown`, and mark it while `old`.
 */
export function useChoice<C, T>(choice: () => C, load: (chosen: C) => Promise<T>) {
  const { data: answer, error, reload } = useLoad(async () => {
    const chosen = choice()
    return { chosen, data: await load(chosen) }
  })
  const key = () => JSON.stringify(choice())
  watch(key, reload)
  return {
    data: computed(() => answer.value?.data ?? null),
    shown: computed(() => answer.value?.chosen),
    old: computed(() => !!answer.value && JSON.stringify(answer.value.chosen) !== key()),
    error,
    reload,
  }
}

/**
 * Loads again every two seconds while something is under way, for up to half a
 * minute. Call what it returns when something new is started.
 */
export function useWatching<T>({ data, reload }: { data: Ref<T | null>; reload: () => Promise<void> }, underWay: (data: T) => boolean) {
  const most = 15
  let left = most
  let timer: ReturnType<typeof setTimeout> | undefined
  let gone = false
  const next = () => {
    clearTimeout(timer)
    if (gone) return
    if (data.value === null || !underWay(data.value)) left = most
    else if (left-- > 0) timer = setTimeout(look, 2000)
  }
  async function look() {
    const before = data.value
    await reload()
    if (data.value === before) next() // it did not get an answer, and the next may
  }
  watch(data, next)
  onScopeDispose(() => {
    gone = true
    clearTimeout(timer)
  })
  return () => (left = most)
}

/**
 * Puts focus on the page's title if whatever had it has gone, such as a button
 * that did its job. Otherwise it is back at the top, and a screen reader is lost.
 */
export const keepFocus = () =>
  setTimeout(() => {
    if (!document.activeElement || document.activeElement === document.body) document.querySelector<HTMLElement>('h1')?.focus()
  }, 300) // once a dialog has closed
