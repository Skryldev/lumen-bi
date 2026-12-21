#!/usr/bin/env node
// Translation completeness check: every key present in en.ts must exist in
// fa.ts and vice versa. Exits 1 on missing keys (CI gate, Phase 9).
import { readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const enPath = resolve(here, '../src/i18n/locales/en.ts')
const faPath = resolve(here, '../src/i18n/locales/fa.ts')

// Extract the object literal after `= ` and evaluate its shape by
// transpiling `as const` away. Plain regex brace-matching is fragile; the
// files are TS object literals with quoted string values only, so a JSON-ish
// conversion is safe: strip `as const`, quote bare keys.
function parseLocale(source) {
  const start = source.indexOf('{')
  const end = source.lastIndexOf('}')
  let body = source.slice(start, end + 1)
  body = body.replace(/\sas const\s*$/, '')
  // Quote unquoted keys (word chars followed by colon).
  body = body.replace(/(^|[,{]\s*)([A-Za-z_$][\w$]*)(\s*:)/g, '$1"$2"$3')
  // Single-quoted strings -> double-quoted; escape inner double quotes.
  body = body.replace(/'((?:[^'\\]|\\.)*)'/g, (_, inner) => '"' + inner.replace(/"/g, '\\"') + '"')
  // Remove trailing commas.
  body = body.replace(/,(\s*[}\]])/g, '$1')
  return JSON.parse(body)
}

function flatten(obj, prefix = '') {
  const out = []
  for (const [k, v] of Object.entries(obj)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object') out.push(...flatten(v, key))
    else out.push(key)
  }
  return out
}

const en = flatten(parseLocale(readFileSync(enPath, 'utf8')))
const fa = flatten(parseLocale(readFileSync(faPath, 'utf8')))
const enSet = new Set(en)
const faSet = new Set(fa)

const missingInFa = en.filter((k) => !faSet.has(k))
const missingInEn = fa.filter((k) => !enSet.has(k))

let failed = false
for (const k of missingInFa) {
  console.error(`missing in fa: ${k}`)
  failed = true
}
for (const k of missingInEn) {
  console.error(`missing in en: ${k}`)
  failed = true
}
console.log(`i18n keys: en=${en.length} fa=${fa.length}`)
if (failed) process.exit(1)
console.log('translation completeness: OK')
