import type { SandboxFileEntry } from '@/api/sandbox-studio'

export interface SandboxFileTreeNode extends SandboxFileEntry {
  children: SandboxFileTreeNode[]
  synthetic?: boolean
}

export interface VisibleSandboxFileNode {
  node: SandboxFileTreeNode
  depth: number
}

export function isSafeWorkspacePath(path: string): boolean {
  if (!path || path.includes('\0') || path.startsWith('/') || path.startsWith('\\')) return false
  return !path.split(/[\\/]+/).some((part) => part === '..')
}

export function parentWorkspacePath(path: string): string {
  const normalized = path.replace(/\\/g, '/').replace(/\/+$/, '')
  const index = normalized.lastIndexOf('/')
  return index > 0 ? normalized.slice(0, index) : ''
}

export function joinWorkspacePath(parent: string, child: string): string {
  const left = parent.replace(/\\/g, '/').replace(/^\/+|\/+$/g, '')
  const right = child.replace(/\\/g, '/').replace(/^\/+|\/+$/g, '')
  return [left, right].filter(Boolean).join('/')
}

export function buildSandboxFileTree(entries: SandboxFileEntry[]): SandboxFileTreeNode[] {
  const roots: SandboxFileTreeNode[] = []
  const byLogicalPath = new Map<string, SandboxFileTreeNode>()

  const normalized = entries
    .filter((entry) => entry.path && entry.path !== '.')
    .map((entry) => ({ ...entry, path: entry.path.replace(/\\/g, '/').replace(/^\.\//, '').replace(/\/+$/, '') }))
    .sort((left, right) => left.path.localeCompare(right.path))

  for (const entry of normalized) {
    const parts = entry.path.split('/').filter(Boolean)
    let parentList = roots
    let logicalPath = ''
    for (let index = 0; index < parts.length; index += 1) {
      const part = parts[index]
      logicalPath = logicalPath ? `${logicalPath}/${part}` : part
      const isLeaf = index === parts.length - 1
      let node = byLogicalPath.get(logicalPath)
      if (!node) {
        node = {
          ...(isLeaf ? entry : {
            path: logicalPath,
            name: part,
            kind: 'directory' as const,
          }),
          children: [],
          synthetic: !isLeaf,
        }
        byLogicalPath.set(logicalPath, node)
        parentList.push(node)
      } else if (isLeaf) {
        Object.assign(node, entry, { synthetic: false })
      }
      parentList = node.children
    }
  }

  const sort = (nodes: SandboxFileTreeNode[]) => {
    nodes.sort((left, right) => {
      if (left.kind !== right.kind) return left.kind === 'directory' ? -1 : 1
      return left.name.localeCompare(right.name, undefined, { numeric: true, sensitivity: 'base' })
    })
    nodes.forEach((node) => sort(node.children))
  }
  sort(roots)
  return roots
}

export function flattenSandboxFileTree(
  nodes: SandboxFileTreeNode[],
  expanded: ReadonlySet<string>,
  depth = 0,
): VisibleSandboxFileNode[] {
  const visible: VisibleSandboxFileNode[] = []
  for (const node of nodes) {
    visible.push({ node, depth })
    if (node.kind === 'directory' && expanded.has(node.path)) {
      visible.push(...flattenSandboxFileTree(node.children, expanded, depth + 1))
    }
  }
  return visible
}
