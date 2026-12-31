import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ApiError,
  createCourier,
  fetchCouriers,
  setCourierPassword,
  updateCourier,
  type Courier,
  type CourierFields,
} from '../../api'
import { displayPhone } from '../../phone'
import { PhoneInput } from '../../PhoneInput'

const emptyForm: CourierFields = { full_name: '', phone: '', login: '' }

export function CouriersPage() {
  const queryClient = useQueryClient()
  const couriers = useQuery({ queryKey: ['couriers', 'all'], queryFn: () => fetchCouriers() })

  const [form, setForm] = useState(emptyForm)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const create = useMutation({
    mutationFn: createCourier,
    onSuccess: () => {
      setForm(emptyForm)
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
          <CourierInputs value={form} onChange={setForm} errors={fieldErrors} />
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
                <th>Логин</th>
                <th>Заявок в работе</th>
                <th>Статус</th>
                <th>Пароль</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {couriers.data.map((c) =>
                c.id === editingId ? (
                  <tr key={c.id}>
                    <td colSpan={7}>
                      <EditCourierForm courier={c} onClose={() => setEditingId(null)} />
                    </td>
                  </tr>
                ) : (
                  <tr key={c.id} className={c.is_active ? undefined : 'inactive'}>
                    <td data-label="Имя">{c.full_name}</td>
                    <td data-label="Телефон" className="nowrap">
                      {displayPhone(c.phone)}
                    </td>
                    <td data-label="Логин">{c.login || <span className="muted">не задан</span>}</td>
                    <td data-label="В работе">{c.active_orders}</td>
                    <td data-label="Статус">
                      {c.is_active ? <span className="ok">работает</span> : <span className="muted">отключён</span>}
                    </td>
                    <td data-label="Пароль">
                      <PasswordCell courier={c} />
                    </td>
                    <td className="cell-actions">
                      <button type="button" onClick={() => setEditingId(c.id)}>
                        Изменить
                      </button>{' '}
                      <button type="button" disabled={toggle.isPending} onClick={() => toggle.mutate(c)}>
                        {c.is_active ? 'Отключить' : 'Включить'}
                      </button>
                    </td>
                  </tr>
                ),
              )}
            </tbody>
          </table>
        )}
      </section>
    </section>
  )
}

/** Поля курьера, общие для создания и редактирования. */
function CourierInputs({
  value,
  onChange,
  errors,
}: {
  value: CourierFields
  onChange: (update: (prev: CourierFields) => CourierFields) => void
  errors: Record<string, string>
}) {
  return (
    <>
      <label className="field">
        <span>Имя и фамилия</span>
        <input
          name="full_name"
          value={value.full_name}
          onChange={(e) => onChange((f) => ({ ...f, full_name: e.target.value }))}
          aria-invalid={Boolean(errors.full_name)}
        />
        {errors.full_name && <small className="bad">{errors.full_name}</small>}
      </label>
      <label className="field">
        <span>Телефон</span>
        <PhoneInput
          name="phone"
          autoComplete="off"
          value={value.phone}
          onChange={(phone) => onChange((f) => ({ ...f, phone }))}
          aria-invalid={Boolean(errors.phone)}
        />
        {errors.phone && <small className="bad">{errors.phone}</small>}
      </label>
      <label className="field">
        <span>Логин</span>
        <input
          name="login"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          placeholder="ivan"
          value={value.login}
          onChange={(e) => onChange((f) => ({ ...f, login: e.target.value }))}
          aria-invalid={Boolean(errors.login)}
        />
        {errors.login && <small className="bad">{errors.login}</small>}
      </label>
    </>
  )
}

function EditCourierForm({ courier, onClose }: { courier: Courier; onClose: () => void }) {
  const queryClient = useQueryClient()
  const [form, setForm] = useState<CourierFields>({
    full_name: courier.full_name,
    phone: displayPhone(courier.phone),
    login: courier.login,
  })
  const save = useMutation({
    mutationFn: () => updateCourier(courier.id, form),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['couriers'] })
      onClose()
    },
  })
  const errors = save.error instanceof ApiError ? save.error.fields : {}

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <div className="inline-fields">
        <CourierInputs value={form} onChange={setForm} errors={errors} />
        <button type="submit" className="primary" disabled={save.isPending}>
          Сохранить
        </button>
        <button type="button" onClick={onClose}>
          Отмена
        </button>
      </div>
      {save.isError && !Object.keys(errors).length && <small className="bad">{save.error.message}</small>}
    </form>
  )
}

/** Диспетчер задаёт курьеру пароль; входит курьер по логину или по телефону. */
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
      <small className="muted">Вход: {courier.login && `${courier.login} или `}
        {displayPhone(courier.phone)}. Передайте пароль курьеру лично.</small>
    </form>
  )
}
