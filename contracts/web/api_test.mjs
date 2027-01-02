import test from 'node:test'
import assert from 'node:assert/strict'
import { acknowledgeAlert, restoreSession, signIn } from './src/api.ts'

function response(status, body) {
  return {
    ok: status >= 200 && status < 300,
    status,
    async json() { return body },
  }
}

test('sign in posts JSON with the same-origin cookie', async () => {
  let seen = null
  const fetcher = async (path, init) => {
    seen = { path, init }
    return response(200, { user: { email: 'ana@example.com' }, orgs: [] })
  }
  const result = await signIn('ana@example.com', 'correct horse battery staple', fetcher)
  assert.deepEqual(result, { ok: true })
  assert.equal(seen.path, '/api/v1/session')
  assert.equal(seen.init.method, 'POST')
  assert.equal(seen.init.credentials, 'same-origin')
  assert.equal(seen.init.headers['Content-Type'], 'application/json')
  assert.deepEqual(JSON.parse(seen.init.body), { email: 'ana@example.com', password: 'correct horse battery staple' })
})

for (const [status, error] of [[401, 'invalid credentials'], [403, 'organization not allowed'], [429, 'too many attempts'], [415, 'json required']]) {
  test(`sign in shows the API error message for ${status}`, async () => {
    const result = await signIn('ana@example.com', 'wrong', async () => response(status, { error }))
    assert.deepEqual(result, { ok: false, status, message: error })
  })
}

test('sign in passes an abort signal so a stuck request cannot hang forever', async () => {
  let seen = null
  const fetcher = async (path, init) => {
    seen = init
    return response(200, {})
  }
  const result = await signIn('ana@example.com', 'pw', fetcher)
  assert.deepEqual(result, { ok: true })
  assert.ok(seen.signal instanceof AbortSignal)
})

test('a valid session on load signs in without the form', async () => {
  let seen = null
  const fetcher = async (path, init) => {
    seen = { path, init }
    return response(204, null)
  }
  const result = await restoreSession(fetcher)
  assert.deepEqual(result, { signedIn: true })
  assert.equal(seen.path, '/api/v1/session')
  assert.equal(seen.init.method, 'GET')
  assert.equal(seen.init.credentials, 'same-origin')
  assert.equal(seen.init.body, undefined)
  assert.ok(seen.init.signal instanceof AbortSignal)
})

test('a 401 on load shows the sign-in form', async () => {
  const result = await restoreSession(async () => response(401, { error: 'no session' }))
  assert.deepEqual(result, { signedIn: false })
})

test('a session probe that cannot reach the API shows the sign-in form', async () => {
  for (const status of [500, 503]) {
    const result = await restoreSession(async () => response(status, { error: 'could not check session' }))
    assert.deepEqual(result, { signedIn: false })
  }
})

test('acknowledge posts with same-origin credentials and no body', async () => {
  let seen = null
  const fetcher = async (path, init) => {
    seen = { path, init }
    return response(200, { id: 7, acked_by: 2, acked_at: '2026-12-30T09:20:00Z' })
  }
  const result = await acknowledgeAlert(7, fetcher)
  assert.deepEqual(result, { ok: true, ackedAt: '2026-12-30T09:20:00Z' })
  assert.equal(seen.path, '/api/v1/alerts/7/acknowledge')
  assert.equal(seen.init.method, 'POST')
  assert.equal(seen.init.credentials, 'same-origin')
  assert.equal(seen.init.body, undefined)
  assert.ok(seen.init.signal instanceof AbortSignal)
})

for (const [status, error] of [[401, 'no session'], [403, 'not allowed'], [404, 'alert not found']]) {
  test(`acknowledge shows the API error message for ${status}`, async () => {
    const result = await acknowledgeAlert(7, async () => response(status, { error }))
    assert.deepEqual(result, { ok: false, status, message: error })
  })
}
