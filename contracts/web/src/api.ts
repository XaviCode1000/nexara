export interface ResponseLike {
  ok: boolean
  status: number
  json(): Promise<unknown>
}

export type Fetcher = (path: string, init?: RequestInit) => Promise<ResponseLike>

export type SignInResult =
  | { ok: true }
  | { ok: false; status: number; message: string }

export async function signIn(email: string, password: string, fetcher: Fetcher = fetch as unknown as Fetcher): Promise<SignInResult> {
  const response = await fetcher('/api/v1/session', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ email, password }),
    signal: AbortSignal.timeout(15_000),
  })
  if (response.ok) return { ok: true }
  let message = `HTTP ${response.status}`
  try {
    const body = await response.json() as { error?: unknown }
    if (body && typeof body.error === 'string' && body.error) message = body.error
  } catch {
    // Keep the HTTP status fallback when the body is not JSON.
  }
  return { ok: false, status: response.status, message }
}
