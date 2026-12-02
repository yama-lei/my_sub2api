// Generates apidocs.json, the code-mode API reference served by the management
// MCP endpoint, from the web console's typed API client (frontend/src/api).
//
//   node backend/internal/managementmcp/apidocs/generate.mjs
//
// It resolves types by name across frontend/src/api and frontend/src/types,
// so request/response shapes stay in sync with what the console actually sends.
import fs from 'node:fs'
import path from 'node:path'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const repo = path.resolve(here, '../../../..')
const frontend = path.join(repo, 'frontend')
const require = createRequire(path.join(frontend, 'package.json'))
const ts = require('typescript')

const METHODS = new Set(['get', 'post', 'put', 'delete', 'patch'])
const MAX_TYPES_CHARS = 6000
const MAX_EXPR_CHARS = 600

function walkFiles(dir) {
  const out = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      if (entry.name !== '__tests__') out.push(...walkFiles(full))
    } else if (entry.name.endsWith('.ts') && !entry.name.endsWith('.spec.ts') && !entry.name.endsWith('.d.ts')) {
      out.push(full)
    }
  }
  return out.sort()
}

const parse = (file) => ts.createSourceFile(file, fs.readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true)
const apiFiles = walkFiles(path.join(frontend, 'src/api')).map(parse)
const typeFiles = walkFiles(path.join(frontend, 'src/types')).map(parse)

// Global type table: name -> declaration text (first declaration wins).
const types = new Map()
for (const sf of [...apiFiles, ...typeFiles]) {
  sf.forEachChild(function visit(node) {
    if ((ts.isInterfaceDeclaration(node) || ts.isTypeAliasDeclaration(node) || ts.isEnumDeclaration(node)) && !types.has(node.name.text)) {
      types.set(node.name.text, { text: node.getText(sf).replace(/^export\s+/, ''), node })
    }
    if (ts.isModuleDeclaration(node)) ts.forEachChild(node, visit)
  })
}

const BUILTIN = new Set(['Promise', 'Record', 'Partial', 'Pick', 'Omit', 'Array', 'AbortSignal', 'Blob', 'File', 'FormData', 'Date', 'Readonly', 'Required', 'ReadonlyArray', 'Map', 'Set'])

function referencedTypes(node, acc = new Set()) {
  if (!node) return acc
  const visit = (n) => {
    if (ts.isTypeReferenceNode(n)) {
      const name = n.typeName.getText()
      if (!BUILTIN.has(name)) acc.add(name)
    }
    if (ts.isExpressionWithTypeArguments(n) && ts.isIdentifier(n.expression)) acc.add(n.expression.text)
    ts.forEachChild(n, visit)
  }
  visit(node)
  return acc
}

// Resolve referenced type declarations breadth-first, two levels deep, bounded.
function typeDocs(roots) {
  const seen = new Set()
  const out = []
  let size = 0
  let frontier = [...roots]
  for (let depth = 0; depth < 3 && frontier.length; depth++) {
    const next = []
    for (const name of frontier) {
      if (seen.has(name)) continue
      seen.add(name)
      const decl = types.get(name)
      if (!decl) continue
      if (size + decl.text.length > MAX_TYPES_CHARS) continue
      out.push(name)
      size += decl.text.length
      next.push(...referencedTypes(decl.node))
    }
    frontier = next
  }
  return out
}

function stringConsts(sf) {
  const consts = new Map()
  sf.forEachChild((node) => {
    if (!ts.isVariableStatement(node)) return
    for (const d of node.declarationList.declarations) {
      if (ts.isIdentifier(d.name) && d.initializer && (ts.isStringLiteral(d.initializer) || ts.isNoSubstitutionTemplateLiteral(d.initializer))) {
        consts.set(d.name.text, d.initializer.text)
      }
    }
  })
  return consts
}

function urlTemplate(arg, consts) {
  if (ts.isStringLiteral(arg) || ts.isNoSubstitutionTemplateLiteral(arg)) return arg.text
  if (ts.isIdentifier(arg) && consts.has(arg.text)) return consts.get(arg.text)
  if (ts.isTemplateExpression(arg)) {
    let out = arg.head.text
    for (const span of arg.templateSpans) {
      const expr = span.expression
      if (ts.isIdentifier(expr) && consts.has(expr.text)) out += consts.get(expr.text)
      else out += ':param'
      out += span.literal.text
    }
    return out
  }
  if (ts.isBinaryExpression(arg) && arg.operatorToken.kind === ts.SyntaxKind.PlusToken) {
    const l = urlTemplate(arg.left, consts)
    const r = urlTemplate(arg.right, consts)
    return l != null ? l + (r ?? ':param') : null
  }
  return null
}

function enclosingFunction(node) {
  for (let n = node.parent; n; n = n.parent) {
    if (ts.isFunctionDeclaration(n) || ts.isMethodDeclaration(n)) return { fn: n, name: n.name?.getText() }
    if ((ts.isArrowFunction(n) || ts.isFunctionExpression(n))) {
      const p = n.parent
      if (p && ts.isVariableDeclaration(p)) return { fn: n, name: p.name.getText(), holder: p.parent?.parent }
      if (p && ts.isPropertyAssignment(p)) return { fn: n, name: p.name.getText() }
    }
  }
  return null
}

function jsDoc(node, sf) {
  const ranges = ts.getLeadingCommentRanges(sf.text, node.getFullStart()) || []
  const docs = ranges.map((r) => sf.text.slice(r.pos, r.end)).filter((c) => c.startsWith('/**'))
  if (!docs.length) return ''
  return docs[docs.length - 1]
    .replace(/^\/\*\*|\*\/$/g, '')
    .split('\n')
    .map((l) => l.replace(/^\s*\*\s?/, '').trim())
    .filter((l) => l && !l.startsWith('@'))
    .join(' ')
    .trim()
}

function signature(fn, sf) {
  const text = fn.getText(sf)
  const body = fn.body ? fn.body.getStart(sf) - fn.getStart(sf) : text.length
  return text.slice(0, body).replace(/\s+/g, ' ').replace(/\s*=>\s*$/, '').trim()
}

const clip = (s, n = MAX_EXPR_CHARS) => (s.length > n ? s.slice(0, n) + ' …' : s)

const entries = new Map()
for (const sf of apiFiles) {
  const consts = stringConsts(sf)
  const rel = path.relative(frontend, sf.fileName)
  const visit = (node) => {
    if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression)) {
      const method = node.expression.name.text
      const target = node.expression.expression.getText(sf)
      if (METHODS.has(method) && /^(apiClient|setupClient|client)$/.test(target) && node.arguments.length) {
        const url = urlTemplate(node.arguments[0], consts)
        if (url && url.startsWith('/')) {
          const clean = url.split('?')[0].replace(/\/+$/, '') || '/'
          const route = clean.replace(/\$\{[^}]*\}/g, ':param')
          const encl = enclosingFunction(node)
          const docHost = encl?.holder ?? encl?.fn
          const roots = new Set()
          if (encl) {
            for (const p of encl.fn.parameters) referencedTypes(p.type, roots)
            referencedTypes(encl.fn.type, roots)
          }
          for (const t of node.typeArguments ?? []) referencedTypes(t, roots)
          const usage = {
            function: encl?.name ?? '',
            file: rel,
            summary: docHost ? jsDoc(docHost, sf) : '',
            signature: encl ? clip(signature(encl.fn, sf), 400) : '',
          }
          const second = node.arguments[1]
          if (second) {
            const text = second.getText(sf).replace(/\s+/g, ' ')
            if (method === 'get' || method === 'delete') {
              if (/params\s*:/.test(text) || method === 'delete') usage[method === 'get' ? 'query' : 'options'] = clip(text)
            } else if (text !== 'undefined') {
              usage.body = clip(text)
            }
          }
          if (method !== 'get' && method !== 'delete' && node.arguments[2]) {
            const opts = node.arguments[2].getText(sf).replace(/\s+/g, ' ')
            if (/params\s*:/.test(opts)) usage.query = clip(opts)
          }
          const key = method.toUpperCase() + ' ' + route
          const entry = entries.get(key) ?? { method: method.toUpperCase(), path: route, usages: [], types: [] }
          if (entry.usages.length < 2) entry.usages.push(usage)
          entry.types = [...new Set([...entry.types, ...typeDocs(roots)])].slice(0, 12)
          entries.set(key, entry)
        }
      }
    }
    ts.forEachChild(node, visit)
  }
  visit(sf)
}

const list = [...entries.values()].sort((a, b) => (a.path + a.method).localeCompare(b.path + b.method))
const typeTable = {}
for (const e of list) for (const name of e.types) typeTable[name] = types.get(name).text
const outFile = path.join(here, 'apidocs.json')
fs.writeFileSync(outFile, JSON.stringify({ endpoints: list, types: typeTable }, null, 0) + '\n')
console.log(`wrote ${list.length} endpoints to ${path.relative(repo, outFile)} (${fs.statSync(outFile).size} bytes)`)
