import { Fragment, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { fetchClients, fetchOrders, statusLabels, type Client } from '../../api'
import { dateFormat } from '../../format'
import { displayPhone } from '../../phone'

/** Клиенты, зарегистрированные сами; по клику — их заказы. */
export function ClientsPage() {
  const clients = useQuery({ queryKey: ['clients'], queryFn: fetchClients })
  const [openId, setOpenId] = useState<number | null>(null)

  return (
    <section className="card">
      <h2>Клиенты</h2>
      {clients.isPending && <p className="muted">Загрузка…</p>}
      {clients.isError && <p className="bad">{clients.error.message}</p>}
      {clients.data?.length === 0 && <p className="muted">Клиентов пока нет. Клиенты регистрируются сами на странице входа.</p>}
      {clients.data && clients.data.length > 0 && (
        <table className="orders cards">
          <thead>
            <tr>
              <th>Имя</th>
              <th>Телефон</th>
              <th>Регистрация</th>
              <th>Заказов</th>
              <th>Последний заказ</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {clients.data.map((c) => (
              <Fragment key={c.id}>
                <tr className={c.is_active ? undefined : 'inactive'}>
                  <td data-label="Имя">{c.full_name || <span className="muted">без имени</span>}</td>
                  <td data-label="Телефон" className="nowrap">
                    {displayPhone(c.phone)}
                  </td>
                  <td data-label="Регистрация">{dateFormat.format(new Date(c.created_at))}</td>
                  <td data-label="Заказов">{c.orders_count}</td>
                  <td data-label="Последний">
                    {c.last_order_at ? dateFormat.format(new Date(c.last_order_at)) : <span className="muted">—</span>}
                  </td>
                  <td className="cell-actions">
                    <button
                      type="button"
                      disabled={c.orders_count === 0}
                      aria-expanded={openId === c.id}
                      onClick={() => setOpenId(openId === c.id ? null : c.id)}
                    >
                      {openId === c.id ? 'Скрыть заказы' : 'Заказы'}
                    </button>
                  </td>
                </tr>
                {openId === c.id && (
                  <tr>
                    <td colSpan={6}>
                      <ClientOrders client={c} />
                    </td>
                  </tr>
                )}
              </Fragment>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}

function ClientOrders({ client }: { client: Client }) {
  const orders = useQuery({
    queryKey: ['orders', 'client', client.id],
    queryFn: () => fetchOrders({ clientId: client.id }),
  })
  if (orders.isPending) return <p className="muted">Загрузка заказов…</p>
  if (orders.isError) return <p className="bad">{orders.error.message}</p>
  if (orders.data.length === 0) return <p className="muted">Заказов нет.</p>
  return (
    <ul className="client-orders">
      {orders.data.map((o) => (
        <li key={o.id}>
          <span className="nowrap">
            <strong>№{o.id}</strong> · {dateFormat.format(new Date(o.created_at))}
          </span>{' '}
          <span className={`status status-${o.status}`}>{statusLabels[o.status]}</span>
          <div>
            {o.recipient_name}, {o.delivery_address}
            {o.courier_name && <span className="muted"> · курьер {o.courier_name}</span>}
          </div>
        </li>
      ))}
    </ul>
  )
}
