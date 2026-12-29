import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ApiError,
  courierChangeStatus,
  fetchCourier,
  fetchCourierOrders,
  fetchCouriers,
  statusLabels,
  type Order,
  type OrderStatus,
} from '../api'
import { dateFormat } from '../format'
import { CourierOrderCard } from './courier/CourierOrderCard'

// До входа по JWT (этап 6) курьер выбирает себя из списка, выбор хранится на телефоне.
const STORAGE_KEY = 'tms.courierId'

function savedCourierId(): number | null {
  const v = Number(localStorage.getItem(STORAGE_KEY))
  return Number.isInteger(v) && v > 0 ? v : null
}

// Сначала то, что уже в пути, потом забранные, потом новые назначения; внутри — по времени создания.
const order: Record<string, number> = { in_transit: 0, picked_up: 1, assigned: 2 }
const byWork = (a: Order, b: Order) =>
  (order[a.status] ?? 9) - (order[b.status] ?? 9) || a.created_at.localeCompare(b.created_at)

export function CourierPage() {
  const [courierId, setCourierId] = useState<number | null>(savedCourierId)

  function choose(id: number | null) {
    if (id) localStorage.setItem(STORAGE_KEY, String(id))
    else localStorage.removeItem(STORAGE_KEY)
    setCourierId(id)
  }

  return (
    <section className="courier-app">
      {courierId ? <CourierWork courierId={courierId} onLogout={() => choose(null)} /> : <ChooseCourier onChoose={choose} />}
    </section>
  )
}

function ChooseCourier({ onChoose }: { onChoose: (id: number) => void }) {
  const couriers = useQuery({ queryKey: ['couriers', 'active'], queryFn: () => fetchCouriers(true) })
  return (
    <div className="card">
      <h1>Кто вы?</h1>
      <p className="muted">Выберите себя в списке. Вход по паролю появится позже.</p>
      {couriers.isPending && <p className="muted">Загрузка…</p>}
      {couriers.isError && <p className="bad">{couriers.error.message}</p>}
      {couriers.data?.length === 0 && <p className="muted">Активных курьеров нет — обратитесь к диспетчеру.</p>}
      <div className="courier-choose">
        {couriers.data?.map((c) => (
          <button key={c.id} type="button" className="big" onClick={() => onChoose(c.id)}>
            {c.full_name}
            <small className="muted">{c.phone}</small>
          </button>
        ))}
      </div>
    </div>
  )
}

function CourierWork({ courierId, onLogout }: { courierId: number; onLogout: () => void }) {
  const queryClient = useQueryClient()
  const [tab, setTab] = useState<'active' | 'closed'>('active')
  const [errors, setErrors] = useState<Record<number, string>>({})

  const me = useQuery({ queryKey: ['courier', courierId], queryFn: () => fetchCourier(courierId), retry: false })
  const active = useQuery({
    queryKey: ['courier', courierId, 'orders', 'active'],
    queryFn: () => fetchCourierOrders(courierId),
    refetchInterval: 30_000,
    enabled: me.isSuccess,
  })
  const closed = useQuery({
    queryKey: ['courier', courierId, 'orders', 'closed'],
    queryFn: () => fetchCourierOrders(courierId, true),
    enabled: me.isSuccess && tab === 'closed',
  })

  const mutation = useMutation({
    mutationFn: (v: { orderId: number; status: OrderStatus; comment?: string }) =>
      courierChangeStatus(courierId, v.orderId, { status: v.status, comment: v.comment }),
    onMutate: (v) => setErrors(({ [v.orderId]: _, ...rest }) => rest),
    onError: (e, v) =>
      setErrors((prev) => ({ ...prev, [v.orderId]: e instanceof ApiError ? e.message : 'Нет связи с сервером, попробуйте ещё раз' })),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ['courier', courierId, 'orders'] }),
  })

  if (me.isError) {
    // Нет ответа сервера — это связь, а не «чужой» курьер: выбор сбрасывать не предлагаем.
    const offline = !(me.error instanceof ApiError)
    return (
      <div className="card">
        <p className="bad">{offline ? 'Нет связи с сервером. Проверьте интернет.' : me.error.message}</p>
        {offline ? (
          <button type="button" className="big" onClick={() => me.refetch()} disabled={me.isFetching}>
            Повторить
          </button>
        ) : (
          <button type="button" onClick={onLogout}>
            Выбрать другого курьера
          </button>
        )}
      </div>
    )
  }

  const list = tab === 'active' ? [...(active.data ?? [])].sort(byWork) : (closed.data ?? [])
  const query = tab === 'active' ? active : closed

  return (
    <>
      <div className="courier-top">
        <div>
          <strong>{me.data?.full_name ?? '…'}</strong>
          {me.data && !me.data.is_active && <small className="bad"> отключён</small>}
        </div>
        <button type="button" className="link" onClick={onLogout}>
          Сменить
        </button>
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
