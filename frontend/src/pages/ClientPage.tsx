import { useState } from 'react'
import { Link } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ApiError,
  cancelClientOrder,
  createClientOrder,
  fetchClientHistory,
  fetchClientOrders,
  fetchClientTracking,
  statusLabels,
  type Order,
} from '../api'
import { useSession } from '../auth'
import { dateFormat } from '../format'
import { OrderForm } from './dispatcher/OrderForm'
import { LiveCourierMap, LiveDistance } from './LiveCourier'

/** Раздел клиента: оформление заказа и «Мои заказы» со статусами и историей. */
export function ClientPage() {
  const session = useSession()
  const [creating, setCreating] = useState(false)
  const [created, setCreated] = useState<Order | null>(null)

  const orders = useQuery({ queryKey: ['client', 'orders'], queryFn: fetchClientOrders, refetchInterval: 30_000 })
  const showForm = creating || (orders.isSuccess && orders.data.length === 0 && !created)

  return (
    <section className="client-app">
      <div className="client-head">
        <h1>Мои заказы</h1>
        {!showForm && (
          <button
            type="button"
            className="primary"
            onClick={() => {
              setCreated(null)
              setCreating(true)
            }}
          >
            Оформить заказ
          </button>
        )}
      </div>

      {showForm && (
        <OrderForm
          title="Новый заказ"
          submitLabel="Оформить заказ"
          create={createClientOrder}
          initial={{ sender_name: session?.user.full_name ?? '', sender_phone: session?.user.login ?? '' }}
          onSaved={(o) => {
            setCreated(o)
            setCreating(false)
          }}
          onCancel={orders.data?.length ? () => setCreating(false) : undefined}
        />
      )}

      {created && (
        <p className="card ok">
          Заказ №{created.id} оформлен. Код отслеживания <code>{created.tracking_code}</code>. Как только курьер возьмёт
          заказ, статус здесь обновится.
        </p>
      )}

      {orders.isPending && <p className="muted">Загрузка…</p>}
      {orders.isError && (
        <p className="bad">
          {orders.error instanceof ApiError ? `Не удалось загрузить заказы: ${orders.error.message}` : 'Нет связи с сервером.'}
        </p>
      )}
      {orders.data?.map((o) => <ClientOrderCard key={o.id} order={o} />)}
    </section>
  )
}

function ClientOrderCard({ order }: { order: Order }) {
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)

  const history = useQuery({
    queryKey: ['client', 'history', order.id, order.status],
    queryFn: () => fetchClientHistory(order.id),
    enabled: open,
  })
  const cancel = useMutation({
    mutationFn: () => cancelClientOrder(order.id),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ['client'] }),
  })
  const canCancel = order.next_statuses.includes('cancelled')
  const delivering = order.status === 'picked_up' || order.status === 'in_transit'
  const [showMap, setShowMap] = useState(false)
  const live = useQuery({
    queryKey: ['client', 'tracking', order.id],
    queryFn: () => fetchClientTracking(order.id),
    enabled: delivering,
    refetchInterval: 15_000,
  })

  return (
    <article className={`card client-card status-border-${order.status}`}>
      <header className="courier-card-head">
        <strong>№{order.id}</strong>
        <span className={`status status-${order.status}`}>{statusLabels[order.status]}</span>
      </header>
      <div className="client-route">
        <div>
          <span className="pin pin-a">A</span> {order.pickup_address}
        </div>
        <div>
          <span className="pin pin-b">B</span> {order.delivery_address}{' '}
          <small className="muted">({order.recipient_name})</small>
        </div>
      </div>
      <div className="muted">
        <small>
          Оформлен {dateFormat.format(new Date(order.created_at))}
          {order.courier_name && <> · курьер {order.courier_name}</>}
          {order.status === 'created' && <> · ищем курьера</>}
        </small>
      </div>

      {delivering && live.data && (
        <div className="live-courier">
          <LiveDistance live={live.data} toLabel="До адреса вручения" />
          <button type="button" className="link" onClick={() => setShowMap((v) => !v)}>
            {showMap ? 'Скрыть карту' : 'Где курьер'}
          </button>
          {showMap && <LiveCourierMap live={live.data} />}
        </div>
      )}
      {delivering && live.isSuccess && !live.data && (
        <p className="muted">
          <small>Местоположение курьера пока неизвестно — оно появится, когда курьер включит геопозицию.</small>
        </p>
      )}

      <div className="client-actions">
        <button type="button" className="link" onClick={() => setOpen((v) => !v)}>
          {open ? 'Скрыть историю' : 'История'}
        </button>
        <Link to={`/track/${order.tracking_code}`}>Страница получателя</Link>
        {canCancel && (
          <button
            type="button"
            className="danger"
            disabled={cancel.isPending}
            onClick={() => {
              if (window.confirm(`Отменить заказ №${order.id}?`)) cancel.mutate()
            }}
          >
            Отменить
          </button>
        )}
      </div>
      {cancel.isError && (
        <p className="bad">{cancel.error instanceof ApiError ? cancel.error.message : 'Нет связи с сервером'}</p>
      )}

      {open && (
        <ol className="history">
          {history.isPending && <li className="muted">Загрузка…</li>}
          {history.data?.map((h) => (
            <li key={h.id}>
              <span className={`status status-${h.to_status}`}>{statusLabels[h.to_status]}</span>{' '}
              <small className="muted">{dateFormat.format(new Date(h.created_at))}</small>
              {h.to_status === 'assigned' && h.courier_name && <> — {h.courier_name}</>}
              {h.comment && h.to_status !== 'assigned' && <div className="muted">{h.comment}</div>}
            </li>
          ))}
        </ol>
      )}
    </article>
  )
}
