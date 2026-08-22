export type SandboxPreviewKind = 'pptx' | 'xlsx' | 'html' | 'image' | 'text' | 'unsupported'

const MIME_KIND: Record<string, SandboxPreviewKind> = {
  'application/vnd.openxmlformats-officedocument.presentationml.presentation': 'pptx',
  'application/vnd.ms-powerpoint': 'pptx',
  'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet': 'xlsx',
  'application/vnd.ms-excel': 'xlsx',
  'text/csv': 'xlsx',
  'text/html': 'html',
  'application/xhtml+xml': 'html',
}

const EXTENSION_KIND: Record<string, SandboxPreviewKind> = {
  pptx: 'pptx',
  ppt: 'pptx',
  xlsx: 'xlsx',
  xls: 'xlsx',
  csv: 'xlsx',
  html: 'html',
  htm: 'html',
  png: 'image',
  jpg: 'image',
  jpeg: 'image',
  gif: 'image',
  webp: 'image',
  svg: 'image',
  txt: 'text',
  md: 'text',
  json: 'text',
  yaml: 'text',
  yml: 'text',
  log: 'text',
  py: 'text',
  js: 'text',
  ts: 'text',
  css: 'text',
  sh: 'text',
}

export function resolveSandboxPreviewKind(
  name: string,
  mimeType?: string,
  manifestKind?: string,
): SandboxPreviewKind {
  const mime = (mimeType || '').split(';')[0].trim().toLowerCase()
  if (MIME_KIND[mime]) return MIME_KIND[mime]
  const kind = (manifestKind || '').toLowerCase()
  if (kind === 'pptx' || kind === 'presentation') return 'pptx'
  if (kind === 'xlsx' || kind === 'spreadsheet') return 'xlsx'
  if (kind === 'html') return 'html'
  if (kind === 'image') return 'image'
  if (kind === 'text') return 'text'
  const extension = name.split('.').pop()?.toLowerCase() || ''
  if (EXTENSION_KIND[extension]) return EXTENSION_KIND[extension]
  if (mime.startsWith('image/')) return 'image'
  if (mime.startsWith('text/') || mime === 'application/json') return 'text'
  return 'unsupported'
}

export const SANDBOX_HTML_CSP = [
  "default-src 'none'",
  "script-src 'unsafe-inline'",
  "style-src 'unsafe-inline'",
  'img-src data: blob:',
  'font-src data:',
  "connect-src 'none'",
  "media-src 'none'",
  "object-src 'none'",
  "frame-src 'none'",
  "worker-src 'none'",
  "form-action 'none'",
  "base-uri 'none'",
].join('; ')

export function buildSandboxHtmlSrcdoc(source: string): string {
  const safeSource = (source || '').replace(/\0/g, '')
  const guard = `<meta http-equiv="Content-Security-Policy" content="${SANDBOX_HTML_CSP}"><meta name="referrer" content="no-referrer">`
  if (/<head(?:\s[^>]*)?>/i.test(safeSource)) {
    return safeSource.replace(/<head(\s[^>]*)?>/i, (head) => `${head}${guard}`)
  }
  return `<!doctype html><html><head>${guard}</head><body>${safeSource}</body></html>`
}
