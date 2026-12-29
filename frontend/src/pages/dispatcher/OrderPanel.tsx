import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  changeStatus,
  fetchCouriers,
  fetchHistory,
  statusLabels,
  type Order,
  type OrderStatus,
  type StatusChange,
} from '../../api'
import { dateFormat } from '../../format'

/** Подпись кнопки перехода в статус. */
const actionLabels: Partial<Record<OrderStatus, string>> = {
  picked_up: 'Забрана у отправителя',
  in_transit: 'В пути',
  delivered: 'Вручена',
  failed: 'Не доставлена',
  cancelled: 'Отменить заявку',
  created: 'Снять курьера',
}

type Props = {
  order: Order
  onEdit: () => void
  onClose: () => void
}

export function OrderPanel({ order, onEdit, onClose }: Props) {
  const queryClient = useQueryClient()
  const [courierId, setCourierId] = useState<number | ''>('')
  const [comment, setComment] = useState('')

  const couriers = useQuery({ queryKey: ['couriers', 'active'], queryFn: () => fetchCouriers(true) })
  const history = useQuery({ queryKey: ['history', order.id], queryFn: () => fetchHistory(order.id) })

  const mutation = useMutation({
    mutationFn: (ch: StatusChange) => changeStatus(order.id, ch),
    onSuccess: () => {
      setComment('')
      setCourierId('')
      queryClient.invalidateQueries({ queryKey: ['orders'] })
      queryClient.invalidateQueries({ queryKey: ['couriers'] })
      queryClient.invalidateQueries({ queryKey: ['history', order.id] })
    },
  })

  const canAssign = order.next_statuses.includes('assigned')
  const actions = order.next_statuses.filter((s) => s !== 'assigned')
  const closed = order.next_statuses.length === 0
  const send = (ch: StatusChange) => mutation.mutate({ ...ch, comment: comment.trim() || undefined })

  return (
    <section className="card order-panel">
      <div className="panel-head">
        <h2>
          Заявка №{order.id} <span className={`status status-${order.status}`}>{statusLabels[order.status]}</span>
        </h2>
        <button type="button" className="link" onClick={onClose} aria-label="Закрыть">
          ✕
        </button>
      </div>

      <dl className="details">
        <dt>Код</dt>
        <dd>
          <code>{order.tracking_code}</code>
        </dd>
        <dt>
          <span className="pin pin-a">A</span> Откуда
        </dt>
        <dd>
          {order.pickup_address}
          <small className="muted">
            {order.sender_name}, {order.sender_phone}
          </small>
        </dd>
        <dt>
          <span className="pin pin-b">B</span> Куда
        </dt>
        <dd>
          {order.delivery_address}
          <small className="muted">
            {order.recipient_name}, {order.recipient_phone}
          </small>
        </dd>
        {order.comment && (
          <>
            <dt>Комментарий</dt>
            <dd className="comment">{order.comment}</dd>
          </>
        )}
        <dt>Курьер</dt>
        <dd>{order.courier_name ?? <span className="muted">не назначен</span>}</dd>
      </dl>

      {!closed && (
        <div className="panel-actions">
          {canAssign && (
            <div className="assign-row">
              <select
                value={courierId}
                onChange={(e) => setCourierId(e.target.value ? Number(e.target.value) : '')}
                aria-label="Курьер"
              >
                <option value="">— курьер —</option>
                {couriers.data
                  ?.filter((c) => c.id !== order.courier_id)
                  .map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.full_name} · заявок: {c.active_orders}
                    </option>
                  ))}
              </select>
              <button
                type="button"
                className="primary"
                disabled={!courierId || mutation.isPending}
                onClick={() => courierId && send({ status: 'assigned', courier_id: courierId })}
              >
                {order.courier_id ? 'Переназначить' : 'Назначить'}
              </button>
            </div>
          )}
          {canAssign && couriers.data?.length === 0 && (
            <small className="muted">Нет активных курьеров — добавьте их на вкладке «Курьеры».</small>
          )}

          <input
            className="status-comment"
            placeholder="Комментарий к смене статуса (необязательно)"
            value={comment}
            onChange={(e) => setComment(e.target.value)}
          />
          <div className="status-buttons">
            {actions.map((s) => (
              <button
                key={s}
                type="button"
                className={s === 'cancelled' || s === 'failed' ? 'danger' : undefined}
                disabled={mutation.isPending}
                onClick={() => {
                  if (s === 'cancelled' && !window.confirm(`Отменить заявку №${order.id}?`)) return
                  send({ status: s })
                }}
              >
                {actionLabels[s] ?? statusLabels[s]}
              </button>
            ))}
            <button type="button" onClick={onEdit} disabled={mutation.isPending}>
              Изменить данные
            </button>
          </div>
          {mutation.isError && <small className="bad">{mutation.error.message}</small>}
        </div>
      )}

      <h3>История</h3>
      {history.isError && <small className="bad">{history.error.message}</small>}
      <ol className="history">
        {history.data?.map((h) => (
          <li key={h.id}>
            <span className="nowrap muted">{dateFormat.format(new Date(h.created_at))}</span>{' '}
            <strong>{statusLabels[h.to_status]}</strong>
            {h.to_status === 'assigned' && h.courier_name && <> — {h.courier_name}</>}
            {h.comment && <span className="comment"> «{h.comment}»</span>}
          </li>
        ))}
      </ol>
    </section>
  )
}
