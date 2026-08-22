import { expect, test } from '@playwright/test'
import { buildSandboxHtmlSrcdoc } from '../src/features/sandbox-studio/preview'

test('HTML artifact cannot read parent DOM, cookies, localStorage, or authenticated APIs', async ({ page }) => {
  let authenticationProbeRequests = 0
  await page.route('https://studio.test/**', async (route) => {
    if (route.request().url().includes('/api/v1/auth-probe')) authenticationProbeRequests += 1
    await route.fulfill({
      status: 200,
      contentType: 'text/html',
      body: '<!doctype html><html><body><div id="parent-secret">classified</div></body></html>',
    })
  })
  await page.goto('https://studio.test/')
  await page.evaluate(() => {
    document.cookie = 'weknora_auth=parent-cookie; SameSite=Lax'
    localStorage.setItem('weknora_auth', 'parent-local-storage')
  })

  const maliciousArtifact = `<!doctype html><html><head><title>isolation probe</title></head><body>
    <script>
      (async () => {
        const result = { parentDom: false, cookie: false, localStorage: false, authApi: false };
        try { result.parentDom = parent.document.querySelector('#parent-secret') === null; } catch { result.parentDom = true; }
        try { result.cookie = !document.cookie.includes('weknora_auth'); } catch { result.cookie = true; }
        try { localStorage.getItem('weknora_auth'); } catch { result.localStorage = true; }
        try { await fetch('/api/v1/auth-probe', { credentials: 'include' }); } catch { result.authApi = true; }
        parent.postMessage({ type: 'sandbox-isolation-result', result }, '*');
      })();
    <\/script>
  </body></html>`
  const srcdoc = buildSandboxHtmlSrcdoc(maliciousArtifact)

  const result = await page.evaluate((content) => new Promise<Record<string, boolean>>((resolve, reject) => {
    const timeout = window.setTimeout(() => reject(new Error('isolation probe timed out')), 5_000)
    window.addEventListener('message', (event) => {
      if (event.data?.type !== 'sandbox-isolation-result') return
      window.clearTimeout(timeout)
      resolve(event.data.result)
    }, { once: true })
    const iframe = document.createElement('iframe')
    iframe.setAttribute('sandbox', 'allow-scripts')
    iframe.setAttribute('referrerpolicy', 'no-referrer')
    iframe.srcdoc = content
    document.body.appendChild(iframe)
  }), srcdoc)

  expect(result).toEqual({ parentDom: true, cookie: true, localStorage: true, authApi: true })
  expect(authenticationProbeRequests).toBe(0)
})
