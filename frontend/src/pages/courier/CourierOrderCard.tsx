import { useState } from 'react'
import { routeUrl, statusLabels, type Order, type OrderStatus } from '../../api'

/** Подпись основной кнопки курьера для перехода в статус. */
const actionLabels: Partial<Record<OrderStatus, string>> = {
  picked_up: 'Забрал у отправителя',
  in_transit: 'Еду к получателю',
  delivered: 'Вручил',
}

type Props = {
  order: Order
  busy: boolean
  error?: string
  onChange: (status: OrderStatus, comment?: string) => void
}

function Stop(props: {
  letter: 'A' | 'B'
  title: string
  address: string
  name: string
  phone: string
  lat: number | null
  lon: number | null
  current: boolean
}) {
  return (
    <div className={`stop${props.current ? ' current' : ''}`}>
      <div className="stop-head">
        <span className={`pin pin-${props.letter.toLowerCase()}`}>{props.letter}</span>
        <span className="muted">{props.title}</span>
      </div>
      <div className="stop-address">{props.address}</div>
      <div className="muted">{props.name}</div>
      <div className="stop-links">
        <a className="btn" href={`tel:${props.phone}`}>
          Позвонить
        </a>
        {props.lat != null && props.lon != null && (
          <a className="btn" href={routeUrl(props.lon, props.lat)} target="_blank" rel="noreferrer">
            Маршрут в 2GIS
          </a>
        )}
      </div>
    </div>
  )
}

export function CourierOrderCard({ order, busy, error, onChange }: Props) {
  const [failing, setFailing] = useState(false)
  const [reason, setReason] = useState('')

  const closed = order.next_statuses.length === 0
  const primary = order.next_statuses.find((s) => s !== 'failed')
  const canFail = order.next_statuses.includes('failed')
  // Пока посылка не забрана, главная точка — отправитель, потом — получатель.
  const atPickup = order.status === 'assigned'

  return (
    <article className={`card courier-card status-border-${order.status}`}>
      <header className="courier-card-head">
        <strong>№{order.id}</strong>
        <span className={`status status-${order.status}`}>{statusLabels[order.status]}</span>
      </header>

      <Stop
        letter="A"
        title="Забрать"
        address={order.pickup_address}
        name={order.sender_name}
        phone={order.sender_phone}
        lat={order.pickup_lat}
        lon={order.pickup_lon}
        current={!closed && atPickup}
      />
      <Stop
        letter="B"
        title="Доставить"
        address={order.delivery_address}
        name={order.recipient_name}
        phone={order.recipient_phone}
        lat={order.delivery_lat}
        lon={order.delivery_lon}
        current={!closed && !atPickup}
      />
      {order.comment && <p className="comment">{order.comment}</p>}

      {!closed && !failing && (
        <div className="courier-actions">
          {primary && (
            <button
              type="button"
              className="primary big"
              disabled={busy}
              onClick={() => {
                if (primary === 'delivered' && !window.confirm(`Заявка №${order.id} вручена получателю?`)) return
                onChange(primary)
              }}
            >
              {actionLabels[primary] ?? statusLabels[primary]}
            </button>
          )}
          {canFail && (
            <button type="button" className="danger" disabled={busy} onClick={() => setFailing(true)}>
              Не удалось доставить
            </button>
          )}
        </div>
      )}

      {failing && (
        <form
          className="courier-actions"
          onSubmit={(e) => {
            e.preventDefault()
            if (reason.trim()) onChange('failed', reason.trim())
          }}
        >
          <label className="field">
            <span>Причина</span>
            <textarea
              rows={2}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              placeholder="Например: получатель не отвечает"
              autoFocus
            />
          </label>
          <button type="submit" className="danger big" disabled={busy || !reason.trim()}>
            Отметить «Не доставлена»
          </button>
          <button type="button" disabled={busy} onClick={() => setFailing(false)}>
            Назад
          </button>
        </form>
      )}
      {error && <p className="bad">{error}</p>}
    </article>
  )
}
