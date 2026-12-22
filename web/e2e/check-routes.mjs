// Compare successful HTTP traffic from the isolated suite with Gin's registered
// API method/path pairs. A negative test alone does not cover a working route.
import { readFileSync } from 'node:fs'
import process from 'node:process'
import { URL } from 'node:url'
const router = readFileSync(new URL('../../internal/handler/router.go', import.meta.url), 'utf8')
const groups = new Map([['engine', '']])
for (const [, key, parent, path] of router.matchAll(/(\w+) := (\w+)\.Group\("([^"]*)"\)/g)) {
  if (!groups.has(parent)) throw new Error('Unknown parent group ' + parent)
  groups.set(key, groups.get(parent) + path)
}
const expected = []
for (const [, group, method, path] of router.matchAll(
  /(\w+)\.(GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)\("([^"]*)"/g,
)) {
  if (!groups.has(group)) throw new Error('Unknown group ' + group)
  expected.push(method + ' ' + groups.get(group) + path)
}
const log = readFileSync(process.argv[2], 'utf8').trim().split('\n')
const errors = log.filter((line) => /^\w+ 5\d\d /.test(line))
const hits = log
  .filter((line) => /^\w+ 2\d\d /.test(line))
  .map((line) => line.replace(/ 2\d\d /, ' '))
const missing = expected.filter((path) => {
  const pattern = new RegExp(
    '^' +
      path
        .split('/')
        .map((part) =>
          part.startsWith(':') ? '[^/]+' : part.replace(/[.*+?^$()|[\]\\{}]/g, '\\$&'),
        )
        .join('/') +
      '$',
  )
  return !hits.some((call) => pattern.test(call))
})
process.stdout.write(
  'Successful API routes: ' +
    (expected.length - missing.length) +
    '/' +
    expected.length +
    ', unexpected 5xx: ' +
    errors.length +
    '\n',
)
if (!expected.length || missing.length || errors.length) {
  for (const p of missing) process.stderr.write('Missing: ' + p + '\n')
  for (const p of errors) process.stderr.write('Error: ' + p + '\n')
  process.exitCode = 1
}
