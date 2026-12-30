import { statusLabels, type Order } from '../../api'
import { dateFormat } from '../../format'
import { displayPhone } from '../../phone'

type Props = {
  orders: Order[]
  selectedId: number | null
  onSelect: (id: number) => void
}

export function OrdersTable({ orders, selectedId, onSelect }: Props) {
  if (orders.length === 0) return <p className="muted">Заявок нет.</p>
  return (
    <div className="table-wrap">
      <table className="orders cards">
        <thead>
          <tr>
            <th>№</th>
            <th>Создана</th>
            <th>Статус</th>
            <th>Откуда</th>
            <th>Куда</th>
            <th>Курьер</th>
            <th>Код</th>
          </tr>
        </thead>
        <tbody>
          {orders.map((o) => (
            <tr
              key={o.id}
              className={o.id === selectedId ? 'selected' : undefined}
              onClick={() => onSelect(o.id)}
              tabIndex={0}
              onKeyDown={(e) => e.key === 'Enter' && onSelect(o.id)}
            >
              <td data-label="№">{o.id}</td>
              <td data-label="Создана" className="nowrap">
                {dateFormat.format(new Date(o.created_at))}
              </td>
              <td data-label="Статус">
                <span className={`status status-${o.status}`}>{statusLabels[o.status]}</span>
              </td>
              <td data-label="Откуда">
                <div>
                  <div>{o.pickup_address}</div>
                  <small className="muted">
                    {o.sender_name}, {displayPhone(o.sender_phone)}
                  </small>
                </div>
              </td>
              <td data-label="Куда">
                <div>
                  <div>{o.delivery_address}</div>
                  <small className="muted">
                    {o.recipient_name}, {displayPhone(o.recipient_phone)}
                  </small>
                  {o.comment && <small className="comment">{o.comment}</small>}
                </div>
              </td>
              <td data-label="Курьер">{o.courier_name ?? <span className="muted">—</span>}</td>
              <td data-label="Код">
                <code>{o.tracking_code}</code>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
