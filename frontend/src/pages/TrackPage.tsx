import { useState, type FormEvent } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { ApiError, fetchTrack, statusLabels, type OrderStatus, type TrackInfo } from '../api'
import { dateFormat } from '../format'
import { LiveCourierMap, LiveDistance } from './LiveCourier'

// Основной путь доставки — шаги индикатора.
const steps: OrderStatus[] = ['created', 'assigned', 'picked_up', 'in_transit', 'delivered']

// Что значит статус для получателя.
const headlines: Record<OrderStatus, string> = {
  created: 'Заказ принят, скоро назначим курьера',
  assigned: 'Курьер назначен и едет за отправлением',
  picked_up: 'Курьер забрал отправление',
  in_transit: 'Курьер везёт отправление к вам',
  delivered: 'Отправление вручено',
  failed: 'Доставить не удалось — мы свяжемся с вами',
  cancelled: 'Доставка отменена',
}

const final = new Set<OrderStatus>(['delivered', 'failed', 'cancelled'])

export function TrackPage() {
  const { code } = useParams()
  return <section className="track">{code ? <TrackInfoView code={code} /> : <TrackForm />}</section>
}

function TrackForm({ initial = '', error }: { initial?: string; error?: string }) {
  const navigate = useNavigate()
  const [value, setValue] = useState(initial)
  function submit(e: FormEvent) {
    e.preventDefault()
    const code = value.trim().toUpperCase()
    if (code) navigate(`/track/${encodeURIComponent(code)}`)
  }
  return (
    <form className="card" onSubmit={submit}>
      <h1>Где моя доставка?</h1>
      <label className="field">
        <span>Код отслеживания из сообщения</span>
        <input
          value={value}
          onChange={(e) => setValue(e.target.value)}
          placeholder="Например, AB2C3D4E"
          autoCapitalize="characters"
          autoComplete="off"
          aria-invalid={Boolean(error)}
        />
        {error && <small className="bad">{error}</small>}
      </label>
      <button type="submit" className="primary big" disabled={!value.trim()}>
        Проверить
      </button>
    </form>
  )
}

function TrackInfoView({ code }: { code: string }) {
  const q = useQuery({
    queryKey: ['track', code],
    queryFn: () => fetchTrack(code),
    retry: (n, e) => !(e instanceof ApiError && e.status === 404) && n < 2,
    // Пока доставка идёт — обновляем раз в 30 секунд, а когда курьер в пути и виден на карте — раз в 15.
    refetchInterval: (query) => {
      const d = query.state.data
      if (d && final.has(d.status)) return false
      return d?.courier ? 15_000 : 30_000
    },
  })

  if (q.isPending) return <p className="muted center">Загрузка…</p>
  if (q.isError) {
    if (q.error instanceof ApiError && q.error.status === 404) {
      return <TrackForm initial={code} error="Доставка с таким кодом не найдена. Проверьте код." />
    }
    return (
      <div className="card">
        <p className="bad">Не удалось загрузить статус. Проверьте интернет и попробуйте ещё раз.</p>
        <button type="button" className="big" onClick={() => q.refetch()}>
          Повторить
        </button>
      </div>
    )
  }
  return <TrackCard t={q.data} />
}

function TrackCard({ t }: { t: TrackInfo }) {
  const reached = new Map(t.timeline.map((e) => [e.status, e.at]))
  const current = steps.indexOf(t.status)
  const broken = t.status === 'failed' || t.status === 'cancelled'

  return (
    <>
      <div className={`card track-head track-${t.status}`}>
        <div className="muted">
          Доставка №{t.order_id} · код <code>{t.tracking_code}</code>
        </div>
        <h1>{headlines[t.status]}</h1>
        {t.courier_name && <p>Курьер: {t.courier_name}</p>}
        <p className="muted">
          {t.recipient_name && <>{t.recipient_name}, </>}
          {t.delivery_address}
        </p>
      </div>

      {t.courier && (
        <section className="card live-courier">
          <LiveDistance live={t.courier} />
          <LiveCourierMap live={t.courier} />
        </section>
      )}

      {!broken && (
        <ol className="card track-steps">
          {steps.map((s, i) => {
            const at = reached.get(s)
            const state = i < current ? 'done' : i === current ? 'current' : 'todo'
            return (
              <li key={s} className={state}>
                <span className="dot" aria-hidden />
                <span className="label">{statusLabels[s]}</span>
                {at && <small className="muted">{dateFormat.format(new Date(at))}</small>}
              </li>
            )
          })}
        </ol>
      )}

      {t.messages.length > 0 && (
        <section className="card">
          <h2>Уведомления</h2>
          <ul className="track-messages">
            {[...t.messages].reverse().map((m, i) => (
              <li key={i}>
                <small className="muted">{dateFormat.format(new Date(m.at))}</small>
                <div>{m.text}</div>
              </li>
            ))}
          </ul>
        </section>
      )}
      <p className="muted center">
        <small>Обновлено {dateFormat.format(new Date(t.updated_at))}</small>
      </p>
    </>
  )
}
