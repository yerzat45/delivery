import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, createCourier, fetchCouriers, updateCourier, type Courier } from '../../api'

export function CouriersPage() {
  const queryClient = useQueryClient()
  const couriers = useQuery({ queryKey: ['couriers', 'all'], queryFn: () => fetchCouriers() })

  const [form, setForm] = useState({ full_name: '', phone: '' })
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const create = useMutation({
    mutationFn: createCourier,
    onSuccess: () => {
      setForm({ full_name: '', phone: '' })
      setFieldErrors({})
      queryClient.invalidateQueries({ queryKey: ['couriers'] })
    },
    onError: (e) => setFieldErrors(e instanceof ApiError ? e.fields : {}),
  })

  const toggle = useMutation({
    mutationFn: (c: Courier) => updateCourier(c.id, { is_active: !c.is_active }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['couriers'] }),
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate(form)
  }

  return (
    <section>
      <form className="card courier-form" onSubmit={submit}>
        <h2>Новый курьер</h2>
        <div className="inline-fields">
          <label className="field">
            <span>Имя и фамилия</span>
            <input
              name="full_name"
              value={form.full_name}
              onChange={(e) => setForm({ ...form, full_name: e.target.value })}
              aria-invalid={Boolean(fieldErrors.full_name)}
            />
            {fieldErrors.full_name && <small className="bad">{fieldErrors.full_name}</small>}
          </label>
          <label className="field">
            <span>Телефон</span>
            <input
              name="phone"
              type="tel"
              placeholder="+7 700 123 45 67"
              value={form.phone}
              onChange={(e) => setForm({ ...form, phone: e.target.value })}
              aria-invalid={Boolean(fieldErrors.phone)}
            />
            {fieldErrors.phone && <small className="bad">{fieldErrors.phone}</small>}
          </label>
          <button type="submit" className="primary" disabled={create.isPending}>
            Добавить
          </button>
        </div>
        {create.isError && !Object.keys(fieldErrors).length && <small className="bad">{create.error.message}</small>}
      </form>

      <section className="card">
        <h2>Курьеры</h2>
        {couriers.isPending && <p className="muted">Загрузка…</p>}
        {couriers.isError && <p className="bad">{couriers.error.message}</p>}
        {toggle.isError && <p className="bad">{toggle.error.message}</p>}
        {couriers.data?.length === 0 && <p className="muted">Курьеров пока нет.</p>}
        {couriers.data && couriers.data.length > 0 && (
          <table className="orders">
            <thead>
              <tr>
                <th>Имя</th>
                <th>Телефон</th>
                <th>Заявок в работе</th>
                <th>Статус</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {couriers.data.map((c) => (
                <tr key={c.id} className={c.is_active ? undefined : 'inactive'}>
                  <td>{c.full_name}</td>
                  <td className="nowrap">{c.phone}</td>
                  <td>{c.active_orders}</td>
                  <td>{c.is_active ? <span className="ok">работает</span> : <span className="muted">отключён</span>}</td>
                  <td>
                    <button type="button" disabled={toggle.isPending} onClick={() => toggle.mutate(c)}>
                      {c.is_active ? 'Отключить' : 'Включить'}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </section>
  )
}
