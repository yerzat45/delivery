import { getSession, setSession, type User } from './auth'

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
  const headers: Record<string, string> = {}
  if (init?.body) headers['Content-Type'] = 'application/json'
  const session = getSession()
  if (session) headers['Authorization'] = `Bearer ${session.token}`

  const res = await fetch(path, { ...init, headers })
  const body = res.status === 204 ? null : await res.json().catch(() => null)
  if (!res.ok) {
    // Токен истёк или отозван (например, курьера отключили) — выходим, страницы покажут вход.
    if (res.status === 401 && session) setSession(null)
    throw new ApiError(res.status, body?.error ?? `HTTP ${res.status}`, body?.fields)
  }
  return body as T
}

export type LoginResponse = { token: string; expires_at: string; user: User }

export async function login(loginName: string, password: string): Promise<User> {
  const r = await request<LoginResponse>('/api/auth/login', {
    method: 'POST',
    body: JSON.stringify({ login: loginName, password }),
  })
  setSession({ token: r.token, expiresAt: r.expires_at, user: r.user })
  return r.user
}

export type Registration = { full_name: string; phone: string; password: string }

/** Регистрация клиента: сразу входит. */
export async function register(r: Registration): Promise<User> {
  const res = await request<LoginResponse>('/api/auth/register', { method: 'POST', body: JSON.stringify(r) })
  setSession({ token: res.token, expiresAt: res.expires_at, user: res.user })
  return res.user
}

export function logout() {
  setSession(null)
}

export function setCourierPassword(id: number, password: string): Promise<void> {
  return request<void>(`/api/couriers/${id}/password`, { method: 'PUT', body: JSON.stringify({ password }) })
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
  /** Клиент, оформивший заказ сам; null — заказ создал диспетчер. */
  client_id: number | null
  client_name: string | null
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

export type OrdersFilter = { status?: OrderStatus; active?: boolean; courierId?: number; clientId?: number }

export async function fetchOrders(filter: OrdersFilter = {}): Promise<Order[]> {
  const qs = new URLSearchParams({ limit: '500' })
  if (filter.status) qs.set('status', filter.status)
  if (filter.active) qs.set('active', 'true')
  if (filter.courierId) qs.set('courier_id', String(filter.courierId))
  if (filter.clientId) qs.set('client_id', String(filter.clientId))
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
  /** Логин для входа; пустой у курьеров, заведённых до появления логинов. */
  login: string
  is_active: boolean
  active_orders: number
  has_account: boolean
  created_at: string
  updated_at: string
}

export async function fetchCouriers(activeOnly = false): Promise<Courier[]> {
  const body = await request<{ items: Courier[] }>(`/api/couriers${activeOnly ? '?active=true' : ''}`)
  return body.items
}

export type CourierFields = Pick<Courier, 'full_name' | 'phone' | 'login'>

export function createCourier(c: CourierFields): Promise<Courier> {
  return request<Courier>('/api/couriers', { method: 'POST', body: JSON.stringify(c) })
}

export function updateCourier(
  id: number,
  c: Partial<CourierFields & Pick<Courier, 'is_active'>>,
): Promise<Courier> {
  return request<Courier>(`/api/couriers/${id}`, { method: 'PATCH', body: JSON.stringify(c) })
}

/** Публичные настройки: ключ 2GIS MapGL и центр карты [долгота, широта]. */
/** Клиент в списке диспетчера: учётная запись и сводка по заказам. */
export type Client = {
  id: number
  phone: string
  full_name: string
  is_active: boolean
  created_at: string
  orders_count: number
  last_order_at: string | null
}

export async function fetchClients(): Promise<Client[]> {
  const body = await request<{ items: Client[] }>('/api/clients')
  return body.items
}

/** Свежая точка курьера для карты диспетчера. */
export type CourierLocation = {
  courier_id: number
  courier_name: string
  lat: number
  lon: number
  accuracy?: number
  recorded_at: string
}

export async function fetchCourierLocations(): Promise<CourierLocation[]> {
  const body = await request<{ items: CourierLocation[] }>('/api/couriers/locations')
  return body.items
}

export type AppConfig = { mapgl_key: string; city: string; map_center: [number, number] | null }

export function fetchConfig(): Promise<AppConfig> {
  return request<AppConfig>('/api/config')
}

// Мобильная часть курьера: курьер определяется по токену.

export function fetchCourierMe(): Promise<Courier> {
  return request<Courier>('/api/courier')
}

export async function fetchCourierOrders(closed = false): Promise<Order[]> {
  const body = await request<{ items: Order[] }>(`/api/courier/orders${closed ? '?closed=true' : ''}`)
  return body.items
}

/** Свободные заказы: созданные и ни на кого не назначенные (без телефонов). */
export async function fetchAvailableOrders(): Promise<Order[]> {
  const body = await request<{ items: Order[] }>('/api/courier/orders/available')
  return body.items
}

/** Взять свободный заказ себе; 409 — его уже взял другой курьер. */
export function takeOrder(orderId: number): Promise<Order> {
  return request<Order>(`/api/courier/orders/${orderId}/take`, { method: 'POST' })
}

/** Геопозиция курьера; tracking=false — сейчас нет заказа в пути, точка не сохранена. */
export function sendCourierLocation(p: { lat: number; lon: number; accuracy?: number }): Promise<{ tracking: boolean }> {
  return request<{ tracking: boolean }>('/api/courier/location', { method: 'POST', body: JSON.stringify(p) })
}

export function courierChangeStatus(orderId: number, change: { status: OrderStatus; comment?: string }): Promise<Order> {
  return request<Order>(`/api/courier/orders/${orderId}/status`, {
    method: 'POST',
    body: JSON.stringify(change),
  })
}

// Раздел клиента: клиент определяется по токену и видит только свои заказы.

export async function fetchClientOrders(): Promise<Order[]> {
  const body = await request<{ items: Order[] }>('/api/client/orders')
  return body.items
}

export function createClientOrder(order: OrderFields): Promise<Order> {
  return request<Order>('/api/client/orders', { method: 'POST', body: JSON.stringify(order) })
}

export async function fetchClientHistory(id: number): Promise<HistoryEntry[]> {
  const body = await request<{ items: HistoryEntry[] }>(`/api/client/orders/${id}/history`)
  return body.items
}

/** Где курьер заказа клиента: пока заказ забран или в пути, иначе null. */
export async function fetchClientTracking(id: number): Promise<LiveCourier | null> {
  const body = await request<{ courier: LiveCourier | null }>(`/api/client/orders/${id}/tracking`)
  return body.courier
}

export function cancelClientOrder(id: number): Promise<Order> {
  return request<Order>(`/api/client/orders/${id}/status`, {
    method: 'POST',
    body: JSON.stringify({ status: 'cancelled' }),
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
  /** Где курьер — только пока заказ в пути. */
  courier: LiveCourier | null
}

/** Где курьер и сколько ему осталось до адреса вручения. */
export type LiveCourier = {
  lat: number
  lon: number
  accuracy?: number
  updated_at: string
  delivery_lat: number
  delivery_lon: number
  distance_m: number
  /** Время в пути по дороге; нет, если расстояние по прямой. */
  duration_s?: number
  by_road: boolean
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
