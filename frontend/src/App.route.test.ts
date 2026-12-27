// Issue #118: the app's whole router, through the component. lib/route.ts
// covers the parsing; this covers what App.svelte does with it -- which
// page fills main, what the tabs say, and what a canary that does not
// exist looks like.
import { render, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import fixture from './dev/fixtures/canary-quiet.json'

const signedIn = { setupRequired: false, ssoAvailable: false, authenticated: true, hasLocalPassword: true, ssoConnected: false, mustChangePassword: false, mustEnrolSecondFactor: false, mustEnrolPasskey: false, hasTOTP: true, username: 'avery', role: 'admin' }

function stubFetch(canaryStatus = 200) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      // Signed in (issue #8): the session is read before the dashboard.
      if (url === '/api/auth/session') return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(signedIn) })
      // #221: the canary page reads /api/canaries/<id>.
      const canaryPage = /^\/api\/canaries\/[^/?]+(\?|$)/.test(url)
      const body = canaryPage
        ? fixture.canary['canary-iot']
        : url.startsWith('/api/canaries')
          ? fixture.canaries
          : url.startsWith('/api/visitors')
            ? fixture.visitors
            : url.startsWith('/api/trace')
              ? fixture.trace
              : url.startsWith('/api/history')
                ? fixture.history
                : fixture.mail
      const ok = canaryPage ? canaryStatus === 200 : true
      return Promise.resolve({ ok, status: ok ? 200 : canaryStatus, json: () => Promise.resolve(body) })
    }),
  )
}

beforeEach(() => {
  // EventSource is issue #44's push channel; jsdom has none, and the
  // component already treats that as "poll only".
  vi.stubGlobal('EventSource', undefined)
})

afterEach(() => {
  location.hash = ''
  vi.unstubAllGlobals()
})

describe('the hash decides which page fills main', () => {
  it('no hash is the cage', async () => {
    stubFetch()
    render(App)
    await waitFor(() => expect(screen.getByRole('main', { name: 'the cage' })).toBeTruthy())
    expect(location.hash).toBe('')
  })

  it('#/canaries/<id> is that canary\'s own page, and the main landmark names it', async () => {
    location.hash = '#/canaries/canary-iot'
    stubFetch()
    const { container } = render(App)
    await waitFor(() => expect(container.querySelector('.strip .svc')).toBeTruthy())
    expect(screen.getByRole('main', { name: 'canary-iot' })).toBeTruthy()
    expect(container.querySelector('.hero')?.textContent).toBe('canary-iot is quiet, and answers when tested.')
    // The cage's own blocks are gone, not merely hidden.
    expect(container.querySelector('.tiles')).toBeNull()
  })

  it('a canary that does not exist says so, and offers the way back', async () => {
    location.hash = '#/canaries/canary-nope'
    stubFetch(404)
    const { container } = render(App)
    await waitFor(() => expect(container.querySelector('.state-line')?.textContent).toContain('no agent called'))
    expect(container.querySelector('.state-line a')?.getAttribute('href')).toBe('#/')
  })

  it('follows a hashchange without a reload', async () => {
    stubFetch()
    const { container } = render(App)
    await waitFor(() => expect(container.querySelector('.tiles')).toBeTruthy())
    location.hash = '#/canaries/canary-iot'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    await waitFor(() => expect(container.querySelector('.strip .svc')).toBeTruthy())
  })
})
