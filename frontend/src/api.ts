export type Health = { status: string; db: string }

export async function fetchHealth(): Promise<Health> {
  const res = await fetch('/api/health')
  const body = (await res.json().catch(() => null)) as Health | null
  if (!res.ok || !body) {
    throw new Error(body ? `API: ${body.status}, БД: ${body.db}` : `HTTP ${res.status}`)
  }
  return body
}

/** Ошибка API: общее сообщение и ошибки по полям формы. */
export class ApiError extends Error {
  status: number
  fields: Record<string, string>

  constructor(status: number, message: string, fields: Record<string, string> = {}) {
    super(message)
    this.status = status
    this.fields = fields
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: init?.body ? { 'Content-Type': 'application/json' } : undefined,
  })
  const body = await res.json().catch(() => null)
  if (!res.ok) {
    throw new ApiError(res.status, body?.error ?? `HTTP ${res.status}`, body?.fields)
  }
  return body as T
}

export type OrderStatus =
  | 'created'
  | 'assigned'
  | 'picked_up'
  | 'in_transit'
  | 'delivered'
  | 'failed'
  | 'cancelled'

export const statusLabels: Record<OrderStatus, string> = {
  created: 'Создана',
  assigned: 'Назначена',
  picked_up: 'Забрана',
  in_transit: 'В пути',
  delivered: 'Вручена',
  failed: 'Не доставлена',
  cancelled: 'Отменена',
}

export type Order = {
  id: number
  tracking_code: string
  status: OrderStatus
  sender_name: string
  sender_phone: string
  pickup_address: string
  pickup_lat: number | null
  pickup_lon: number | null
  recipient_name: string
  recipient_phone: string
  delivery_address: string
  delivery_lat: number | null
  delivery_lon: number | null
  comment: string
  courier_id: number | null
  created_at: string
  updated_at: string
}

export type NewOrder = {
  sender_name: string
  sender_phone: string
  pickup_address: string
  recipient_name: string
  recipient_phone: string
  delivery_address: string
  comment: string
}

export type GeocodeResult = { address: string; lat: number; lon: number }

export async function fetchOrders(status?: OrderStatus): Promise<Order[]> {
  const qs = status ? `?status=${status}` : ''
  const body = await request<{ items: Order[] }>(`/api/orders${qs}`)
  return body.items
}

export function createOrder(order: NewOrder): Promise<Order> {
  return request<Order>('/api/orders', { method: 'POST', body: JSON.stringify(order) })
}

export async function geocode(q: string): Promise<GeocodeResult[]> {
  const body = await request<{ items: GeocodeResult[] }>(`/api/geocode?q=${encodeURIComponent(q)}`)
  return body.items
}
