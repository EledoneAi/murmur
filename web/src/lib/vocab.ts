// Small words and colours the pages share with the console.

function ago(ms: number): string {
  const m = Math.floor(ms / 60000)
  if (m < 1) return 'now'
  if (m < 60) return `${m}m`
  if (m < 48 * 60) return `${Math.floor(m / 60)}h`
  return `${Math.floor(m / 1440)}d`
}

export function agoDate(iso?: string): string {
  if (!iso) return 'never'
  const t = Date.parse(iso)
  return Number.isNaN(t) ? 'never' : ago(Date.now() - t) === 'now' ? 'just now' : ago(Date.now() - t) + ' ago'
}

// initials: a person's letter, two when two people share it
export function initials(handles: string[]): Record<string, string> {
  const first = (h: string) => (h[0] || '?').toUpperCase()
  const count: Record<string, number> = {}
  for (const h of handles) count[first(h)] = (count[first(h)] || 0) + 1
  return Object.fromEntries(handles.map(h => [h, count[first(h)] > 1 && h.length > 1 ? first(h) + h[1] : first(h)]))
}

export const plural = (n: number, one: string, many: string) => (n === 1 ? one : many)

// A person's colour, the same on every screen: on their initial only. The classes are written out in full so
// Tailwind finds them.
const chips = ['bg-p0/12 text-p0', 'bg-p1/12 text-p1', 'bg-p2/12 text-p2', 'bg-p3/12 text-p3',
  'bg-p4/12 text-p4', 'bg-p5/12 text-p5', 'bg-p6/12 text-p6', 'bg-p7/12 text-p7']
export const chip = (colour: number) => chips[((colour % 8) + 8) % 8]
