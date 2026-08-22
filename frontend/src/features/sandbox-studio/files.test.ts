import assert from 'node:assert/strict'
import test from 'node:test'
import { buildSandboxFileTree, flattenSandboxFileTree, isSafeWorkspacePath, joinWorkspacePath } from './files'

test('workspace path helper rejects decoded traversal, absolute, and NUL paths', () => {
  assert.equal(isSafeWorkspacePath('slides/output.pptx'), true)
  assert.equal(isSafeWorkspacePath('../secret'), false)
  assert.equal(isSafeWorkspacePath('slides/../secret'), false)
  assert.equal(isSafeWorkspacePath('/etc/passwd'), false)
  assert.equal(isSafeWorkspacePath('bad\0name'), false)
  assert.equal(joinWorkspacePath('slides', 'deck.pptx'), 'slides/deck.pptx')
})

test('flat workspace entries become a stable directory-first tree', () => {
  const tree = buildSandboxFileTree([
    { path: 'z.txt', name: 'z.txt', kind: 'file' },
    { path: 'reports/table.xlsx', name: 'table.xlsx', kind: 'file' },
    { path: 'reports/deck.pptx', name: 'deck.pptx', kind: 'file' },
  ])
  assert.deepEqual(tree.map((node) => node.name), ['reports', 'z.txt'])
  assert.equal(tree[0].synthetic, true)
  assert.deepEqual(tree[0].children.map((node) => node.name), ['deck.pptx', 'table.xlsx'])
  assert.deepEqual(flattenSandboxFileTree(tree, new Set(['reports'])).map((row) => [row.node.name, row.depth]), [
    ['reports', 0],
    ['deck.pptx', 1],
    ['table.xlsx', 1],
    ['z.txt', 0],
  ])
})
