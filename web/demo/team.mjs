// A made-up team for the pages' demo mode (pnpm demo): the console demo's team, as the hub would send it. Times are
// relative to now.
const min = 60000

export function me() {
  return { handle: 'alice', name: 'Alice Martin', email: 'alice@acme.dev', admin: true, colour: 0, version: 'demo' }
}

export function home() {
  const now = Date.now()
  return {
    brew: 'brew install eledoneai/tap/murmur',
    join: 'murmur join https://murmur.acme.dev',
    install: 'curl -fsSL https://murmur.acme.dev/install.sh | sh',
    devices: [
      { id: 'd1', host: 'alice-mbp', online: true, created: new Date(now - 40 * 24 * 60 * min).toISOString(), last_seen: new Date(now).toISOString() },
      { id: 'd2', host: 'build-box', online: false, created: new Date(now - 9 * 24 * 60 * min).toISOString(), last_seen: new Date(now - 26 * 60 * min).toISOString() },
    ],
  }
}

const iso = m => new Date(Date.now() - m * min).toISOString()

export function adminOverview() {
  return { version: '1.0.0', latest: { version: '1.1.0', url: 'https://github.com/EledoneAi/murmur/releases/tag/v1.1.0', checked: iso(40) },
    newer: true, team: 5, removed: 1, admins: ['alice', 'bob'], signed_in: 7, online: 5, seen_this_week: 7,
    versions: [{ version: '1.0.0', count: 6, behind: '' }, { version: '0.9.4', count: 1, behind: 'older than 1.0.0, the latest' }],
    failing: [adminLaptops().laptops[3]], reported: true, check_hours: 24 }
}

export function adminPeople() {
  const p = (handle, name, colour, x = {}) => ({ handle, name, email: `${handle}@acme.dev`, admin: false, in_admins_env: false, removed: false,
    laptops: 1, online: true, last_seen: iso(1), colour, you: false, ...x })
  return {
    people: [p('alice', 'Alice Martin', 0, { admin: true, you: true, laptops: 2 }), p('bob', 'Bob Okafor', 1, { admin: true, in_admins_env: true }),
      p('carol', 'Carol Diaz', 2), p('dave', 'Dave Lin', 3, { laptops: 2 }), p('erin', 'Erin Novak', 4, { online: false, last_seen: iso(60 * 26) }),
      p('frank', 'Frank Ito', 5, { removed: true, laptops: 0, online: false, last_seen: iso(60 * 24 * 12) })],
    only_admin: false, provider: 'Google',
    join: { allowed_domains: 'acme.dev', allowed_emails: 'contractor@studio.example', allowed_orgs: '' },
  }
}

export function adminLaptops() {
  const l = (id, handle, host, x = {}) => ({ id, handle, email: `${handle}@acme.dev`, host, version: '1.0.0', behind: '', created: iso(60 * 24 * 30),
    last_seen: iso(1), online: true, revoked: false, expired: false, check: { ok: true, at: iso(60 * 3), failing: [] }, ...x })
  return { laptops: [l('d1', 'alice', 'alice-mbp'), l('d2', 'alice', 'build-box', { online: false, last_seen: iso(60 * 26) }),
    l('d3', 'bob', 'bob-mbp'), l('d4', 'dave', 'dave-x1', { version: '0.9.4', behind: 'older than 1.0.0, the latest',
      check: { ok: false, at: iso(60 * 5), failing: [{ name: 'hooks', detail: 'no murmur hook in settings.json' }] } }),
    l('d5', 'carol', 'carol-mbp'), l('d6', 'dave', 'dave-desk'), l('d7', 'frank', 'frank-mbp', { revoked: true, online: false, last_seen: iso(60 * 24 * 12) })] }
}

export function adminSettings() {
  return { settings: { token_days: 90, sends_per_minute: 50, loop_max: 40, loop_minutes: 10, max_laptops: 10,
    ignored_paths: 'traces/**\n*.lock', update_policy: 'auto', min_version: '1.0.0', release_check: true,
    agreements: 'Before you change a file another agent changes, message that agent and agree on who does what.\nAsk a person only for decisions, with options.',
    check_hours: 24, btw: true, btw_per_hour: 30 },
    updated: iso(60 * 5), updated_by: 'alice' }
}

export function adminEvents() {
  const e = (m, kind, actor, subject = '', detail = '') => ({ at: iso(m), kind, actor, subject, detail })
  return { events: [e(3, 'laptop signed in', 'carol', 'carol-mbp'), 
    e(60 * 5, 'settings changed', 'alice', '', 'agreements, check_hours'), e(60 * 26, 'signed in', 'erin'),
    e(60 * 24 * 12, 'person removed', 'alice', 'frank'), e(60 * 24 * 12, 'laptop revoked', 'alice', 'd7', 'frank-mbp')],
    skip: 0, newer: null, older: null }
}
