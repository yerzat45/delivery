export type Health = { status: string; db: string }

export async function fetchHealth(): Promise<Health> {
  const res = await fetch('/api/health')
  const body = (await res.json().catch(() => null)) as Health | null
  if (!res.ok || !body) {
    throw new Error(body ? `API: ${body.status}, БД: ${body.db}` : `HTTP ${res.status}`)
  }
  return body
}
