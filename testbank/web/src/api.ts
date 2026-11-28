export interface Preview {
  name: string
  image: string
  state: string
  created: string
  expires?: string
  kept: boolean
  pinned: boolean
  url?: string
}

export interface Bank {
  domain: string
  scheme: string
  maxAge: number
  sweepEvery: number
  now: string
  previews: Preview[]
  log: string[]
  engine?: string
}

export type Action = 'keep' | 'unkeep' | 'restart' | 'remove'

export async function fetchBank(): Promise<Bank> {
  const res = await fetch('./api/bank', { cache: 'no-store' })
  if (!res.ok) throw new Error(`The bank answered ${res.status}`)
  return res.json()
}

export async function act(name: string, action: Action): Promise<void> {
  const path = `./api/previews/${encodeURIComponent(name)}`
  const res = action === 'remove'
    ? await fetch(path, { method: 'DELETE' })
    : await fetch(`${path}/${action}`, { method: 'POST' })
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    throw new Error(body?.error ?? `The bank answered ${res.status}`)
  }
}

export function duration(ms: number): string {
  const minutes = Math.max(0, Math.round(ms / 60000))
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  if (h === 0) return `${m} min`
  return m === 0 ? `${h} h` : `${h} h ${m} min`
}
