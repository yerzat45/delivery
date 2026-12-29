import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ApiError,
  courierChangeStatus,
  fetchCourierMe,
  fetchCourierOrders,
  statusLabels,
  type Order,
  type OrderStatus,
} from '../api'
import { dateFormat } from '../format'
import { CourierOrderCard } from './courier/CourierOrderCard'

// Сначала то, что уже в пути, потом забранные, потом новые назначения; внутри — по времени создания.
const order: Record<string, number> = { in_transit: 0, picked_up: 1, assigned: 2 }
const byWork = (a: Order, b: Order) =>
  (order[a.status] ?? 9) - (order[b.status] ?? 9) || a.created_at.localeCompare(b.created_at)

export function CourierPage() {
  return (
    <section className="courier-app">
      <CourierWork />
    </section>
  )
}

function CourierWork() {
  const queryClient = useQueryClient()
  const [tab, setTab] = useState<'active' | 'closed'>('active')
  const [errors, setErrors] = useState<Record<number, string>>({})

  const me = useQuery({ queryKey: ['courier', 'me'], queryFn: fetchCourierMe, retry: false })
  const active = useQuery({
    queryKey: ['courier', 'orders', 'active'],
    queryFn: () => fetchCourierOrders(),
    refetchInterval: 30_000,
    enabled: me.isSuccess,
  })
  const closed = useQuery({
    queryKey: ['courier', 'orders', 'closed'],
    queryFn: () => fetchCourierOrders(true),
    enabled: me.isSuccess && tab === 'closed',
  })

  const mutation = useMutation({
    mutationFn: (v: { orderId: number; status: OrderStatus; comment?: string }) =>
      courierChangeStatus(v.orderId, { status: v.status, comment: v.comment }),
    onMutate: (v) => setErrors(({ [v.orderId]: _, ...rest }) => rest),
    onError: (e, v) =>
      setErrors((prev) => ({ ...prev, [v.orderId]: e instanceof ApiError ? e.message : 'Нет связи с сервером, попробуйте ещё раз' })),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ['courier', 'orders'] }),
  })

  if (me.isError) {
    // Нет ответа сервера — это связь: вход не сбрасываем, предлагаем повторить.
    // Истёкший или отозванный вход (401) сбрасывается в api.ts, и страница уходит на вход.
    const offline = !(me.error instanceof ApiError)
    return (
      <div className="card">
        <p className="bad">{offline ? 'Нет связи с сервером. Проверьте интернет.' : me.error.message}</p>
        <button type="button" className="big" onClick={() => me.refetch()} disabled={me.isFetching}>
          Повторить
        </button>
      </div>
    )
  }

  const list = tab === 'active' ? [...(active.data ?? [])].sort(byWork) : (closed.data ?? [])
  const query = tab === 'active' ? active : closed

  return (
    <>
      <div className="courier-top">
        <strong>{me.data?.full_name ?? '…'}</strong>
      </div>

      <div className="courier-tabs" role="tablist">
        <button type="button" role="tab" aria-selected={tab === 'active'} onClick={() => setTab('active')}>
          В работе{active.data ? ` (${active.data.length})` : ''}
        </button>
        <button type="button" role="tab" aria-selected={tab === 'closed'} onClick={() => setTab('closed')}>
          Завершённые
        </button>
      </div>

      {query.isPending && <p className="muted">Загрузка…</p>}
      {query.isError && (
        <p className="bad">
          {query.error instanceof ApiError ? `Не удалось загрузить заявки: ${query.error.message}` : 'Нет связи с сервером.'}
        </p>
      )}
      {query.isSuccess && list.length === 0 && (
        <p className="muted center">{tab === 'active' ? 'Заявок в работе нет.' : 'Завершённых заявок пока нет.'}</p>
      )}

      {tab === 'active' &&
        list.map((o) => (
          <CourierOrderCard
            key={o.id}
            order={o}
            busy={mutation.isPending && mutation.variables?.orderId === o.id}
            error={errors[o.id]}
            onChange={(status, comment) => mutation.mutate({ orderId: o.id, status, comment })}
          />
        ))}

      {tab === 'closed' && list.length > 0 && (
        <ul className="card closed-list">
          {list.map((o) => (
            <li key={o.id}>
              <strong>№{o.id}</strong> <span className={`status status-${o.status}`}>{statusLabels[o.status]}</span>
              <div>{o.delivery_address}</div>
              <small className="muted">{dateFormat.format(new Date(o.updated_at))}</small>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
