// Holds types.ts to the dashboard API document (#222). The document's
// schemas come from src/test/dashboard-schemas.json, which the Go contract
// test (gate/contracttest) writes from docs/api/dashboard.yaml and fails on
// when it is stale. types.ts is read with the TypeScript compiler's parser,
// so nothing new is installed.
//
// For each type that describes an API answer: member names both ways, `?`
// against `required`, `| null` against a nullable schema, literal unions
// against `enum`, and arrays and nested types by following the mapping.
// Every type in types.ts must be in typeToSchema or notAPIShape, so a new
// type cannot be skipped.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import ts from 'typescript'
import { describe, expect, it } from 'vitest'

const typesPath = join(__dirname, 'types.ts')
const schemasPath = join(__dirname, '..', 'test', 'dashboard-schemas.json')

type Schema = {
  $ref?: string
  type?: string | string[]
  enum?: unknown[]
  const?: unknown
  properties?: Record<string, Schema>
  required?: string[]
  items?: Schema
  allOf?: Schema[]
  oneOf?: Schema[]
  anyOf?: Schema[]
  not?: Schema
}

/** Type name in types.ts -> the schema it describes: a name in
 * components.schemas, or "Schema.member" for a schema the document writes
 * inline (a member's own enum). */
const typeToSchema: Record<string, string> = {
  AgentKind: 'AgentKind',
  CanaryStatus: 'HealthState',
  RunStage: 'ScanStage',
  RunTrigger: 'ScanRunTrigger',
  RunVerdict: 'ScanVerdict',
  CanaryRun: 'ScanRunOpen',
  CanaryLastRun: 'ScanRunLast',
  CanaryDbRefresh: 'DBRefreshFailure',
  VisitorKind: 'VisitorKind',
  Range: 'Range',
  CredentialConflict: 'CredentialConflict',
  Canary: 'Canary',
  SelfTestGrade: 'SelfTestServiceResult.grade',
  SelfTestServiceResult: 'SelfTestServiceResult',
  CanariesResponse: 'CanariesResponse',
  VisitorCanaryHits: 'VisitorCanaryHits',
  Visitor: 'Visitor',
  VisitorsResponse: 'VisitorsResponse',
  TraceHit: 'TraceHit',
  TraceCanary: 'TraceCanary',
  LastHit: 'LastHit',
  TraceResponse: 'Trace',
  HistoryState: 'HistoryState',
  HistoryEndReason: 'StatePeriod.end_reason',
  HistoryPeriod: 'StatePeriod',
  HistorySummary: 'StateSummary',
  MailStatus: 'MailStatus',
  HistoryResponse: 'HistoryResponse',
  CanaryFacts: 'CanaryFacts',
  CanarySettingFact: 'CanarySettingFact',
  SelfTestRunSummary: 'SelfTestRunSummary',
  CanaryPageResponse: 'CanaryPageResponse',
  RunRecord: 'ScanRunSummary',
  RunsResponse: 'CanaryRunsResponse',
  StorageStatus: 'StorageStatus',
  KeepPeriod: 'KeepPeriod',
  KeepStatus: 'KeepSettings',
  PhoneAlertChannel: 'PhoneAlertChannel',
  PhoneAlertsStatus: 'PhoneAlertsStatus',
  SignInHold: 'SignInHold',
  SignInHoldsResponse: 'SignInHoldsResponse',
}

/** Types in types.ts that are not an API answer, with why. */
const notAPIShape: Record<string, string> = {}

/** Open unions: literals the frontend names for autocomplete beside any other
 * string. The schema must be a plain string; the literals are not compared. */
const openUnions: Record<string, string> = {
  Lane: 'the server sends the lane as a plain string with no closed set (Canary.lane, "Not a closed set"); the four literals are only named so they autocomplete',
}

/** Members the document has and types.ts leaves out, as "Type.member", each
 * with why. Empty means types.ts models every member. */
const leftOut: Record<string, string> = {
  'Canary.poisoner_names': 'the frontend reads the bait names from facts.poisoner_names (lib/canary/facts.ts), never from the canary itself',
  'CanaryPageResponse.canary.poisoner_names': 'the same member, on the canary inside a canary page: unused there too',
}
const usedLeftOut = new Set<string>()

/** Members that types.ts writes as a plain `string` where the document has a
 * fixed list of values, as "Owner.member" (the path the failure message
 * prints), each with why. Anything not listed here fails. */
const plainStringForEnum: Record<string, string> = {}
const usedPlainString = new Set<string>()

const schemas = JSON.parse(readFileSync(schemasPath, 'utf8')) as Record<string, Schema>
const source = ts.createSourceFile(typesPath, readFileSync(typesPath, 'utf8'), ts.ScriptTarget.Latest, true)

type Decl = ts.InterfaceDeclaration | ts.TypeAliasDeclaration
const decls = new Map<string, Decl>()
for (const st of source.statements) {
  if (ts.isInterfaceDeclaration(st) || ts.isTypeAliasDeclaration(st)) decls.set(st.name.text, st)
}

const where = (n: ts.Node) => `types.ts:${source.getLineAndCharacterOfPosition(n.getStart(source)).line + 1}`

function refName(s: Schema): string | null {
  return s.$ref ? s.$ref.slice(s.$ref.lastIndexOf('/') + 1) : null
}

/** The schema behind a $ref, however many refs deep. */
function deref(s: Schema): Schema {
  let cur = s
  for (let i = 0; cur.$ref && i < 20; i++) cur = schemas[refName(cur)!]
  return cur
}

/** The name a schema goes by when it is a reference, or an allOf of one
 * reference with refinements that name no member. */
function identity(s: Schema): string | null {
  const direct = refName(s)
  if (direct) return direct
  const refs = (s.allOf ?? []).filter((x) => x.$ref)
  if (refs.length === 1 && (s.allOf ?? []).every((x) => x.$ref || !x.properties)) return refName(refs[0])
  return null
}

/** Members and required names of a schema, with allOf and refs folded in. */
function flatten(s: Schema, props: Record<string, Schema>, required: Set<string>): void {
  const r = deref(s)
  for (const [k, v] of Object.entries(r.properties ?? {})) props[k] = v
  for (const k of r.required ?? []) required.add(k)
  for (const part of r.allOf ?? []) flatten(part, props, required)
}

function isNullBranch(s: Schema): boolean {
  return s.type === 'null'
}

/** Whether a schema accepts null, and the schema without that. */
function nullability(s: Schema): { nullable: boolean; rest: Schema } {
  const r = s
  const branches = r.oneOf ?? r.anyOf
  if (branches && branches.some(isNullBranch)) {
    const kept = branches.filter((b) => !isNullBranch(b))
    return { nullable: true, rest: kept.length === 1 ? kept[0] : { ...r, oneOf: kept, anyOf: undefined } }
  }
  if (Array.isArray(r.type) && r.type.includes('null')) {
    const t = r.type.filter((x) => x !== 'null')
    const enumNoNull = r.enum?.filter((x) => x !== null)
    return { nullable: true, rest: { ...r, type: t.length === 1 ? t[0] : t, enum: enumNoNull } }
  }
  return { nullable: false, rest: r }
}

function literalValues(n: ts.TypeNode): string[] | null {
  if (ts.isLiteralTypeNode(n) && ts.isStringLiteral(n.literal)) return [n.literal.text]
  if (ts.isUnionTypeNode(n)) {
    const out: string[] = []
    for (const t of n.types) {
      const v = literalValues(t)
      if (!v) return null
      out.push(...v)
    }
    return out
  }
  return null
}

function isNullType(n: ts.TypeNode): boolean {
  return n.kind === ts.SyntaxKind.NullKeyword || (ts.isLiteralTypeNode(n) && n.literal.kind === ts.SyntaxKind.NullKeyword)
}

function isOpenString(n: ts.TypeNode): boolean {
  // (string & {})
  const t = ts.isParenthesizedTypeNode(n) ? n.type : n
  return ts.isIntersectionTypeNode(t) && t.types.some((x) => x.kind === ts.SyntaxKind.StringKeyword)
}

/** The members a type node brings, following local interfaces and
 * intersections. */
function membersOf(n: ts.TypeNode): ts.TypeElement[] | null {
  if (ts.isTypeLiteralNode(n)) return [...n.members]
  if (ts.isParenthesizedTypeNode(n)) return membersOf(n.type)
  if (ts.isIntersectionTypeNode(n)) {
    const out: ts.TypeElement[] = []
    for (const t of n.types) {
      const m = membersOf(t)
      if (!m) return null
      out.push(...m)
    }
    return out
  }
  if (ts.isTypeReferenceNode(n) && ts.isIdentifier(n.typeName)) {
    const d = decls.get(n.typeName.text)
    if (d && ts.isInterfaceDeclaration(d)) return [...d.members]
    if (d && ts.isTypeAliasDeclaration(d)) return membersOf(d.type)
  }
  return null
}

const problems: string[] = []
const fail = (n: ts.Node, msg: string) => problems.push(`${where(n)}: ${msg}`)

function compareType(n: ts.TypeNode, schema: Schema, at: string): void {
  // null
  let nodes: ts.TypeNode[] = ts.isUnionTypeNode(n) ? [...n.types] : [n]
  const tsNull = nodes.some(isNullType)
  nodes = nodes.filter((x) => !isNullType(x))
  const { nullable, rest } = nullability(schema)
  if (tsNull !== nullable) {
    fail(n, `${at}: types.ts ${tsNull ? 'allows' : 'does not allow'} null, the document ${nullable ? 'allows' : 'does not allow'} it`)
  }
  const node = nodes.length === 1 ? nodes[0] : null
  const target = deref(rest)

  // Literal union (or one literal) against an enum.
  if (nodes.length > 0 && nodes.every((x) => literalValues(x))) {
    const lits = nodes.flatMap((x) => literalValues(x)!)
    const want = (target.enum ?? []).filter((x) => x !== null).map(String).sort()
    const got = [...new Set(lits)].sort()
    if (JSON.stringify(want) !== JSON.stringify(got)) {
      fail(n, `${at}: literals ${JSON.stringify(got)} differ from the document's enum ${JSON.stringify(want)}`)
    }
    return
  }
  if (!node) {
    fail(n, `${at}: a union types.ts writes that this test does not follow`)
    return
  }
  const inner = ts.isParenthesizedTypeNode(node) ? node.type : node

  if (inner.kind === ts.SyntaxKind.StringKeyword) {
    const fixed = (target.enum ?? []).filter((x) => x !== null)
    if (fixed.length > 0) {
      if (at in plainStringForEnum) usedPlainString.add(at)
      else fail(inner, `${at}: a plain string, but the document has a fixed list ${JSON.stringify(fixed)} (narrow the type, or list it in plainStringForEnum with a reason)`)
    }
    return need(inner, at, target, 'string')
  }
  if (inner.kind === ts.SyntaxKind.NumberKeyword) {
    if (target.type !== 'integer' && target.type !== 'number') fail(inner, `${at}: number, but the document says ${JSON.stringify(target.type)}`)
    return
  }
  if (inner.kind === ts.SyntaxKind.BooleanKeyword) return need(inner, at, target, 'boolean')
  if (ts.isArrayTypeNode(inner)) {
    if (target.type !== 'array' || !target.items) {
      fail(inner, `${at}: an array, but the document says ${JSON.stringify(target.type)}`)
      return
    }
    return compareType(inner.elementType, target.items, `${at}[]`)
  }
  if (ts.isTypeReferenceNode(inner) && ts.isIdentifier(inner.typeName)) {
    const name = inner.typeName.text
    const decl = decls.get(name)
    if (!decl) {
      fail(inner, `${at}: names ${name}, which types.ts does not declare`)
      return
    }
    if (name in openUnions) return need(inner, at, target, 'string', true)
    const mapped = typeToSchema[name]
    if (!mapped) {
      fail(inner, `${at}: ${name} is in neither typeToSchema nor notAPIShape`)
      return
    }
    const id = identity(rest)
    if (id !== null) {
      if (id !== mapped) fail(inner, `${at}: ${name} is mapped to ${mapped}, but the document has ${id} here`)
    } else if (mapped !== at) {
      fail(inner, `${at}: ${name} is mapped to ${mapped}, but the document writes this schema inline at ${at}`)
    }
    return
  }
  const members = membersOf(inner)
  if (members) return compareMembers(inner, members, rest, at)
  fail(inner, `${at}: a type form this test does not follow`)
}

function need(n: ts.Node, at: string, target: Schema, type: string, open = false): void {
  if (target.type !== type) fail(n, `${at}: ${type}, but the document says ${JSON.stringify(target.type)}`)
  if (open && target.enum) fail(n, `${at}: an open union, but the document has an enum`)
}

function compareMembers(n: ts.Node, members: readonly ts.TypeElement[], schema: Schema, at: string, owner?: string): void {
  const props: Record<string, Schema> = {}
  const required = new Set<string>()
  flatten(schema, props, required)
  const seen = new Set<string>()
  // An intersection may restate a member (Canary & { upgrade_available }):
  // the last one is what applies.
  const byName = new Map<string, ts.TypeElement>()
  for (const m of members) {
    if (!ts.isPropertySignature(m) || !m.name || !m.type) {
      fail(m, `${at}: a member form this test does not follow`)
      continue
    }
    byName.set(m.name.getText(source).replace(/^['"]|['"]$/g, ''), m)
  }
  for (const [name, m] of byName) {
    if (!ts.isPropertySignature(m) || !m.type) continue
    seen.add(name)
    const prop = props[name]
    if (!prop) {
      fail(m, `${at}.${name} is in types.ts but not in the document`)
      continue
    }
    const optionalHere = !!m.questionToken
    const optionalDoc = !required.has(name)
    if (optionalHere !== optionalDoc) {
      fail(m, `${at}.${name}: types.ts says ${optionalHere ? 'optional (?)' : 'required'}, the document says ${optionalDoc ? 'not in required' : 'required'}`)
    }
    compareType(m.type, prop, `${owner ?? at}.${name}`.replace(/^\./, ''))
  }
  for (const name of Object.keys(props)) {
    if (seen.has(name)) continue
    const key = `${owner ?? at}.${name}`
    if (key in leftOut) usedLeftOut.add(key)
    else fail(n, `${at}.${name} is in the document but not in types.ts (list it in leftOut with a reason if that is deliberate)`)
  }
}

function compareDecl(name: string, decl: Decl, schemaPath: string): void {
  let schema: Schema | undefined
  const [root, ...rest] = schemaPath.split('.')
  schema = schemas[root]
  for (const p of rest) schema = schema?.properties?.[p]
  if (!schema) {
    fail(decl, `${name} is mapped to ${schemaPath}, which the document does not hold`)
    return
  }
  if (ts.isInterfaceDeclaration(decl)) return compareMembers(decl, decl.members, schema, name, schemaPath)
  const t = decl.type
  const lits = literalValues(t)
  // An alias names the values; where the document's member is nullable the
  // `| null` is written at the use, not in the alias.
  if (lits) return compareType(t, nullability(schema).rest, schemaPath)
  if (isOpenString(t) || (ts.isUnionTypeNode(t) && t.types.some(isOpenString))) return
  const members = membersOf(t)
  if (members) return compareMembers(decl, members, schema, name, schemaPath)
  fail(decl, `${name}: a type form this test does not follow`)
}

describe('types.ts matches docs/api/dashboard.yaml', () => {
  it('names every type in types.ts in one of the tables, and no other', () => {
    const wrong: string[] = []
    for (const [name, decl] of decls) {
      const tables = [name in typeToSchema, name in notAPIShape, name in openUnions].filter(Boolean).length
      if (tables === 0) wrong.push(`${where(decl)}: ${name} is in neither typeToSchema, notAPIShape nor openUnions: say which API shape it describes, or why it is none`)
      if (tables > 1) wrong.push(`${name} is in more than one table`)
    }
    for (const table of [typeToSchema, notAPIShape, openUnions]) {
      for (const name of Object.keys(table)) if (!decls.has(name)) wrong.push(`a table names ${name}, which types.ts does not declare`)
    }
    for (const [name, why] of [...Object.entries(notAPIShape), ...Object.entries(openUnions), ...Object.entries(leftOut), ...Object.entries(plainStringForEnum)]) {
      if (!why.trim()) wrong.push(`${name} has no reason`)
    }
    for (const [name, schema] of Object.entries(typeToSchema)) {
      const [root, ...rest] = schema.split('.')
      let s: Schema | undefined = schemas[root]
      for (const p of rest) s = s?.properties?.[p]
      if (!s) wrong.push(`typeToSchema[${name}] = ${schema}, which the document does not hold`)
    }
    expect(wrong).toEqual([])
  })

  it('agrees with the document on every member, requirement, null and enum', () => {
    problems.length = 0
    for (const [name, schemaPath] of Object.entries(typeToSchema)) {
      const decl = decls.get(name)
      if (decl) compareDecl(name, decl, schemaPath)
    }
    for (const name of Object.keys(openUnions)) {
      const decl = decls.get(name)
      // Lane: a plain string in the document wherever it is used.
      if (decl && ts.isTypeAliasDeclaration(decl) && !isOpenString(decl.type) && !(ts.isUnionTypeNode(decl.type) && decl.type.types.some(isOpenString))) {
        problems.push(`${where(decl)}: ${name} is listed in openUnions but is not an open union`)
      }
    }
    expect([...new Set(problems)]).toEqual([])
  })

  it('keeps leftOut to members that are still left out', () => {
    const stale = Object.keys(leftOut).filter((k) => !usedLeftOut.has(k))
    expect(stale).toEqual([])
  })

  it('keeps plainStringForEnum to members that are still a plain string', () => {
    const stale = Object.keys(plainStringForEnum).filter((k) => !usedPlainString.has(k))
    expect(stale).toEqual([])
  })
})
