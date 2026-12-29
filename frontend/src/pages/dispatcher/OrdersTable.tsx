import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { fetchOrders, statusLabels, type OrderStatus } from '../../api'

const dateFormat = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'short', timeStyle: 'short' })

export function OrdersTable() {
  const [status, setStatus] = useState<OrderStatus | ''>('')
  const query = useQuery({
    queryKey: ['orders', status],
    queryFn: () => fetchOrders(status || undefined),
  })

  return (
    <section className="card">
      <div className="table-head">
        <h2>Заявки</h2>
        <label>
          Статус:{' '}
          <select value={status} onChange={(e) => setStatus(e.target.value as OrderStatus | '')}>
            <option value="">все</option>
            {Object.entries(statusLabels).map(([code, label]) => (
              <option key={code} value={code}>
                {label}
              </option>
            ))}
          </select>
        </label>
      </div>

      {query.isPending && <p className="muted">Загрузка…</p>}
      {query.isError && <p className="bad">Не удалось загрузить заявки: {query.error.message}</p>}
      {query.data?.length === 0 && <p className="muted">Заявок пока нет.</p>}
      {query.data && query.data.length > 0 && (
        <div className="table-wrap">
          <table className="orders">
            <thead>
              <tr>
                <th>№</th>
                <th>Создана</th>
                <th>Статус</th>
                <th>Откуда</th>
                <th>Куда</th>
                <th>Код</th>
              </tr>
            </thead>
            <tbody>
              {query.data.map((o) => (
                <tr key={o.id}>
                  <td>{o.id}</td>
                  <td className="nowrap">{dateFormat.format(new Date(o.created_at))}</td>
                  <td>
                    <span className={`status status-${o.status}`}>{statusLabels[o.status]}</span>
                  </td>
                  <td>
                    <div>{o.pickup_address}</div>
                    <small className="muted">
                      {o.sender_name}, {o.sender_phone}
                    </small>
                  </td>
                  <td>
                    <div>{o.delivery_address}</div>
                    <small className="muted">
                      {o.recipient_name}, {o.recipient_phone}
                    </small>
                    {o.comment && <small className="comment">{o.comment}</small>}
                  </td>
                  <td>
                    <code>{o.tracking_code}</code>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
