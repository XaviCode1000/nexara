export interface ResponseLike {
  ok: boolean
  status: number
  json(): Promise<unknown>
}

export type Fetcher = (path: string, init?: RequestInit) => Promise<ResponseLike>

export type SignInResult =
  | { ok: true }
  | { ok: false; status: number; message: string }

async function responseError(response: ResponseLike): Promise<string> {
  let message = `HTTP ${response.status}`
  try {
    const body = await response.json() as { error?: unknown }
    if (body && typeof body.error === 'string' && body.error) message = body.error
  } catch {
    // Keep the HTTP status fallback when the body is not JSON.
  }
  return message
}

export async function signIn(email: string, password: string, fetcher: Fetcher = fetch as unknown as Fetcher): Promise<SignInResult> {
  const response = await fetcher('/api/v1/session', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ email, password }),
    signal: AbortSignal.timeout(15_000),
  })
  if (response.ok) return { ok: true }
  return { ok: false, status: response.status, message: await responseError(response) }
}

export type SessionResult = { signedIn: boolean }

export async function restoreSession(fetcher: Fetcher = fetch as unknown as Fetcher): Promise<SessionResult> {
  const response = await fetcher('/api/v1/session', {
    method: 'GET',
    credentials: 'same-origin',
    headers: { Accept: 'application/json' },
    signal: AbortSignal.timeout(15_000),
  })
  return { signedIn: response.ok }
}

export type AcknowledgeResult =
  | { ok: true; ackedAt: string }
  | { ok: false; status: number; message: string }

export async function acknowledgeAlert(id: number | string, fetcher: Fetcher = fetch as unknown as Fetcher): Promise<AcknowledgeResult> {
  const response = await fetcher(`/api/v1/alerts/${encodeURIComponent(String(id))}/acknowledge`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { Accept: 'application/json' },
    signal: AbortSignal.timeout(15_000),
  })
  if (response.ok) {
    let ackedAt = ''
    try {
      const body = await response.json() as { acked_at?: unknown }
      if (body && typeof body.acked_at === 'string') ackedAt = body.acked_at
    } catch {
      // The acknowledgement was saved; keep the response usable without a time.
    }
    return { ok: true, ackedAt }
  }
  return { ok: false, status: response.status, message: await responseError(response) }
}
