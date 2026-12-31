// What the hub answers, as it sends it. Everything that came from a laptop is text and only ever drawn as text.

export type Me = { handle: string; name?: string; email: string; admin: boolean; colour: number; version: string }

// SignIn is what a signed-out visitor needs to sign in.
export type SignIn = { provider: string; dev: boolean }

export type Device = { id: string; host: string; online: boolean; created: string; last_seen?: string }

// brew and join are the two lines that install murmur and join this hub; install is the script, for laptops without Homebrew
export type Home = { brew: string; join: string; install: string; devices: Device[] }

export class HubError extends Error {
  constructor(message: string, readonly status: number, readonly field?: string) { super(message) }
}

async function call<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, { credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, ...init })
  } catch {
    throw new HubError('The hub did not answer. Check your connection and try again.', 0)
  }
  const body = await res.json().catch(() => ({}))
  if (!res.ok) throw new HubError(body.error || body.result || `The hub answered ${res.status}.`, res.status, body.field)
  return body as T
}

export const get = <T>(path: string) => call<T>(path)
export const post = <T>(path: string, data: unknown) => call<T>(path, { method: 'POST', body: JSON.stringify(data) })

// me is who is signed in, or how to sign in.
export async function me(): Promise<{ me: Me } | { signIn: SignIn }> {
  const res = await fetch('/api/me', { credentials: 'same-origin', headers: { Accept: 'application/json' } })
  const body = await res.json().catch(() => ({}))
  if (res.status === 401) return { signIn: body as SignIn }
  if (!res.ok) throw new HubError(body.error || `The hub answered ${res.status}.`, res.status)
  return { me: body as Me }
}

// signIn sends a signed-out visitor to sign in, and back here afterwards.
export function signIn() {
  location.href = '/login?next=' + encodeURIComponent(location.pathname + location.search)
}
