import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, createCourier, fetchCouriers, setCourierPassword, updateCourier, type Courier } from '../../api'
import { displayPhone } from '../../phone'
import { PhoneInput } from '../../PhoneInput'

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
            <PhoneInput
              name="phone"
              autoComplete="off"
              value={form.phone}
              onChange={(phone) => setForm((f) => ({ ...f, phone }))}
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
          <table className="orders cards">
            <thead>
              <tr>
                <th>Имя</th>
                <th>Телефон</th>
                <th>Заявок в работе</th>
                <th>Статус</th>
                <th>Вход с телефона</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {couriers.data.map((c) => (
                <tr key={c.id} className={c.is_active ? undefined : 'inactive'}>
                  <td data-label="Имя">{c.full_name}</td>
                  <td data-label="Телефон" className="nowrap">
                    {displayPhone(c.phone)}
                  </td>
                  <td data-label="В работе">{c.active_orders}</td>
                  <td data-label="Статус">
                    {c.is_active ? <span className="ok">работает</span> : <span className="muted">отключён</span>}
                  </td>
                  <td data-label="Вход">
                    <PasswordCell courier={c} />
                  </td>
                  <td className="cell-actions">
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

/** Диспетчер задаёт курьеру пароль; логин курьера — его телефон. */
function PasswordCell({ courier }: { courier: Courier }) {
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [password, setPassword] = useState('')
  const [done, setDone] = useState(false)
  const mutation = useMutation({
    mutationFn: () => setCourierPassword(courier.id, password),
    onSuccess: () => {
      setOpen(false)
      setPassword('')
      setDone(true)
      queryClient.invalidateQueries({ queryKey: ['couriers'] })
    },
  })

  if (!open) {
    return (
      <span className="password-cell">
        {courier.has_account ? <span className="ok">есть</span> : <span className="muted">нет</span>}
        {done && <small className="ok"> пароль сохранён</small>}
        <button type="button" className="link" onClick={() => (setOpen(true), setDone(false))}>
          {courier.has_account ? 'Сменить пароль' : 'Задать пароль'}
        </button>
      </span>
    )
  }
  return (
    <form
      className="password-form"
      onSubmit={(e) => {
        e.preventDefault()
        mutation.mutate()
      }}
    >
      <input
        type="text"
        autoComplete="new-password"
        placeholder="Новый пароль, от 8 символов"
        value={password}
        onChange={(e) => setPassword(e.target.value)}
        aria-label={`Пароль для ${courier.full_name}`}
        autoFocus
      />
      <button type="submit" className="primary" disabled={mutation.isPending || password.length < 8}>
        Сохранить
      </button>
      <button type="button" onClick={() => setOpen(false)}>
        Отмена
      </button>
      {mutation.isError && <small className="bad">{mutation.error.message}</small>}
      <small className="muted">Логин: {displayPhone(courier.phone)}. Передайте пароль курьеру лично.</small>
    </form>
  )
}
