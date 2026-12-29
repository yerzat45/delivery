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
  courier_name: string | null
  created_at: string
  updated_at: string
  next_statuses: OrderStatus[]
}

export type OrderFields = {
  sender_name: string
  sender_phone: string
  pickup_address: string
  recipient_name: string
  recipient_phone: string
  delivery_address: string
  comment: string
}

export type OrdersFilter = { status?: OrderStatus; active?: boolean; courierId?: number }

export async function fetchOrders(filter: OrdersFilter = {}): Promise<Order[]> {
  const qs = new URLSearchParams({ limit: '500' })
  if (filter.status) qs.set('status', filter.status)
  if (filter.active) qs.set('active', 'true')
  if (filter.courierId) qs.set('courier_id', String(filter.courierId))
  const body = await request<{ items: Order[] }>(`/api/orders?${qs}`)
  return body.items
}

export function getOrder(id: number): Promise<Order> {
  return request<Order>(`/api/orders/${id}`)
}

export function createOrder(order: OrderFields): Promise<Order> {
  return request<Order>('/api/orders', { method: 'POST', body: JSON.stringify(order) })
}

export function updateOrder(id: number, order: OrderFields): Promise<Order> {
  return request<Order>(`/api/orders/${id}`, { method: 'PUT', body: JSON.stringify(order) })
}

export type StatusChange = { status: OrderStatus; courier_id?: number; comment?: string }

export function changeStatus(id: number, change: StatusChange): Promise<Order> {
  return request<Order>(`/api/orders/${id}/status`, { method: 'POST', body: JSON.stringify(change) })
}

export type HistoryEntry = {
  id: number
  from_status: OrderStatus | null
  to_status: OrderStatus
  courier_id: number | null
  courier_name: string | null
  comment: string
  created_at: string
}

export async function fetchHistory(id: number): Promise<HistoryEntry[]> {
  const body = await request<{ items: HistoryEntry[] }>(`/api/orders/${id}/history`)
  return body.items
}

export type GeocodeResult = { address: string; lat: number; lon: number }

export async function geocode(q: string): Promise<GeocodeResult[]> {
  const body = await request<{ items: GeocodeResult[] }>(`/api/geocode?q=${encodeURIComponent(q)}`)
  return body.items
}

export type Courier = {
  id: number
  full_name: string
  phone: string
  is_active: boolean
  active_orders: number
  created_at: string
  updated_at: string
}

export async function fetchCouriers(activeOnly = false): Promise<Courier[]> {
  const body = await request<{ items: Courier[] }>(`/api/couriers${activeOnly ? '?active=true' : ''}`)
  return body.items
}

export function createCourier(c: { full_name: string; phone: string }): Promise<Courier> {
  return request<Courier>('/api/couriers', { method: 'POST', body: JSON.stringify(c) })
}

export function updateCourier(
  id: number,
  c: Partial<Pick<Courier, 'full_name' | 'phone' | 'is_active'>>,
): Promise<Courier> {
  return request<Courier>(`/api/couriers/${id}`, { method: 'PATCH', body: JSON.stringify(c) })
}

/** Публичные настройки: ключ 2GIS MapGL и центр карты [долгота, широта]. */
export type AppConfig = { mapgl_key: string; city: string; map_center: [number, number] | null }

export function fetchConfig(): Promise<AppConfig> {
  return request<AppConfig>('/api/config')
}

// Мобильная часть курьера. До этапа 6 курьер передаётся в пути, потом — из JWT.

export function fetchCourier(courierId: number): Promise<Courier> {
  return request<Courier>(`/api/courier/${courierId}`)
}

export async function fetchCourierOrders(courierId: number, closed = false): Promise<Order[]> {
  const body = await request<{ items: Order[] }>(`/api/courier/${courierId}/orders${closed ? '?closed=true' : ''}`)
  return body.items
}

export function courierChangeStatus(
  courierId: number,
  orderId: number,
  change: { status: OrderStatus; comment?: string },
): Promise<Order> {
  return request<Order>(`/api/courier/${courierId}/orders/${orderId}/status`, {
    method: 'POST',
    body: JSON.stringify(change),
  })
}

/** Ссылка на маршрут в 2GIS от текущего местоположения до точки. */
export function routeUrl(lon: number, lat: number): string {
  return `https://2gis.ru/directions/points/%7C${lon.toFixed(6)}%2C${lat.toFixed(6)}`
}

// Отслеживание для получателя (публично, по коду).

export type TrackInfo = {
  tracking_code: string
  order_id: number
  status: OrderStatus
  recipient_name: string
  delivery_address: string
  courier_name: string
  created_at: string
  updated_at: string
  timeline: { status: OrderStatus; at: string }[]
  messages: { text: string; at: string }[]
}

export function fetchTrack(code: string): Promise<TrackInfo> {
  return request<TrackInfo>(`/api/track/${encodeURIComponent(code)}`)
}

export type Notification = {
  id: number
  channel: 'web' | 'whatsapp'
  event: OrderStatus
  recipient: string
  text: string
  state: 'queued' | 'sent' | 'failed' | 'skipped'
  attempts: number
  last_error: string
  created_at: string
  sent_at: string | null
}

export async function fetchNotifications(orderId: number): Promise<Notification[]> {
  const body = await request<{ items: Notification[] }>(`/api/orders/${orderId}/notifications`)
  return body.items
}

export function trackUrl(code: string): string {
  return `${window.location.origin}/track/${code}`
}
