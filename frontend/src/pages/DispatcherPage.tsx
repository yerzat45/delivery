import { useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { fetchOrders, getOrder, statusLabels, type OrderStatus } from '../api'
import { OrderForm } from './dispatcher/OrderForm'
import { OrderPanel } from './dispatcher/OrderPanel'
import { OrdersMap } from './dispatcher/OrdersMap'
import { OrdersTable } from './dispatcher/OrdersTable'

type Filter = OrderStatus | 'active' | ''
type Mode = 'view' | 'new' | 'edit'

export function DispatcherPage() {
  const [filter, setFilter] = useState<Filter>('active')
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [mode, setMode] = useState<Mode>('view')
  const [notice, setNotice] = useState<string | null>(null)
  const sideRef = useRef<HTMLDivElement>(null)

  // На узком экране панель стоит под картой: показываем её, когда выбрали заявку или открыли форму.
  function revealSide() {
    if (!window.matchMedia('(max-width: 900px)').matches) return
    requestAnimationFrame(() => sideRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' }))
  }

  const orders = useQuery({
    queryKey: ['orders', 'list', filter],
    queryFn: () =>
      fetchOrders(filter === 'active' ? { active: true } : filter ? { status: filter } : {}),
    refetchInterval: 30_000,
  })
  // Выбранная заявка грузится отдельно: она может выпасть из фильтра после смены статуса.
  const selected = useQuery({
    queryKey: ['orders', 'one', selectedId],
    queryFn: () => getOrder(selectedId!),
    enabled: selectedId != null,
  })

  function select(id: number) {
    setSelectedId(id)
    setMode('view')
    setNotice(null)
    revealSide()
  }

  const order = selectedId != null ? (selected.data ?? null) : null

  return (
    <section className="dispatcher">
      <div className="toolbar">
        <label>
          Показать:{' '}
          <select value={filter} onChange={(e) => setFilter(e.target.value as Filter)}>
            <option value="active">активные</option>
            <option value="">все</option>
            {Object.entries(statusLabels).map(([code, label]) => (
              <option key={code} value={code}>
                {label}
              </option>
            ))}
          </select>
        </label>
        {orders.data && <span className="muted">заявок: {orders.data.length}</span>}
        <button
          type="button"
          className="primary"
          onClick={() => {
            setMode('new')
            setSelectedId(null)
            setNotice(null)
            revealSide()
          }}
        >
          + Новая заявка
        </button>
      </div>

      <div className="dispatcher-grid">
        <OrdersMap orders={orders.data ?? []} selected={mode === 'new' ? null : order} onSelect={select} />
        <div className="side" ref={sideRef}>
          {notice && <p className="card ok">{notice}</p>}
          {mode === 'new' && (
            <OrderForm
              onSaved={(o) => {
                select(o.id)
                setNotice(`Заявка №${o.id} создана, код отслеживания ${o.tracking_code}`)
              }}
              onCancel={() => setMode('view')}
            />
          )}
          {mode === 'edit' && order && (
            <OrderForm key={order.id} order={order} onSaved={() => setMode('view')} onCancel={() => setMode('view')} />
          )}
          {mode === 'view' && order && (
            <OrderPanel key={order.id} order={order} onEdit={() => setMode('edit')} onClose={() => setSelectedId(null)} />
          )}
          {mode === 'view' && selectedId != null && selected.isError && (
            <p className="card bad">{selected.error.message}</p>
          )}
          {mode === 'view' && selectedId == null && !notice && (
            <p className="card muted">Выберите заявку в списке или на карте.</p>
          )}
        </div>
      </div>

      <section className="card">
        {orders.isPending && <p className="muted">Загрузка…</p>}
        {orders.isError && <p className="bad">Не удалось загрузить заявки: {orders.error.message}</p>}
        {orders.data && <OrdersTable orders={orders.data} selectedId={selectedId} onSelect={select} />}
      </section>
    </section>
  )
}
