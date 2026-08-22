import assert from 'node:assert/strict'
import test from 'node:test'
import { buildSandboxHtmlSrcdoc, resolveSandboxPreviewKind, SANDBOX_HTML_CSP } from './preview'

test('preview selection is MIME-first and extension-fallback', () => {
  assert.equal(resolveSandboxPreviewKind('fake.html', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'), 'xlsx')
  assert.equal(resolveSandboxPreviewKind('deck.pptx'), 'pptx')
  assert.equal(resolveSandboxPreviewKind('site.html', undefined, 'html'), 'html')
  assert.equal(resolveSandboxPreviewKind('unknown.bin'), 'unsupported')
})

test('HTML preview injects an isolation CSP before untrusted document content', () => {
  const srcdoc = buildSandboxHtmlSrcdoc('<html><head><title>probe</title></head><body><script>top.location="/"</script></body></html>')
  assert.ok(srcdoc.indexOf('Content-Security-Policy') < srcdoc.indexOf('<title>'))
  assert.ok(srcdoc.includes("connect-src 'none'"))
  assert.ok(srcdoc.includes("base-uri 'none'"))
  assert.equal(SANDBOX_HTML_CSP.includes('allow-same-origin'), false)
})
