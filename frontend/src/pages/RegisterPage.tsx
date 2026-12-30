import { useState, type FormEvent } from 'react'
import { Link, Navigate, useNavigate } from 'react-router'
import { useMutation } from '@tanstack/react-query'
import { ApiError, register, type Registration } from '../api'
import { homeFor, useSession } from '../auth'
import { PhoneInput } from '../PhoneInput'

/** Регистрация клиента: имя, телефон (он же логин) и пароль. */
export function RegisterPage() {
  const session = useSession()
  const navigate = useNavigate()
  const [form, setForm] = useState<Registration>({ full_name: '', phone: '', password: '' })
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const mutation = useMutation({
    mutationFn: () => register(form),
    onSuccess: (user) => navigate(homeFor(user.role), { replace: true }),
    onError: (e) => setFieldErrors(e instanceof ApiError ? e.fields : {}),
  })

  if (session && !mutation.isPending && !mutation.isSuccess) {
    return <Navigate to={homeFor(session.user.role)} replace />
  }

  function set<K extends keyof Registration>(key: K, value: string) {
    setForm((f) => ({ ...f, [key]: value }))
    setFieldErrors(({ [key]: _, ...rest }) => rest)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    mutation.mutate()
  }

  const field = (key: keyof Registration, label: string, props: Record<string, string> = {}) => (
    <label className="field">
      <span>{label}</span>
      <input
        name={key}
        value={form[key]}
        onChange={(e) => set(key, e.target.value)}
        aria-invalid={Boolean(fieldErrors[key])}
        {...props}
      />
      {fieldErrors[key] && <small className="bad">{fieldErrors[key]}</small>}
    </label>
  )

  return (
    <section className="login">
      <form className="card" onSubmit={submit}>
        <h1>Регистрация</h1>
        {field('full_name', 'Имя', { autoComplete: 'name' })}
        <label className="field">
          <span>Телефон (будет логином)</span>
          <PhoneInput
            name="phone"
            value={form.phone}
            onChange={(v) => set('phone', v)}
            aria-invalid={Boolean(fieldErrors.phone)}
          />
          {fieldErrors.phone && <small className="bad">{fieldErrors.phone}</small>}
        </label>
        {field('password', 'Пароль, не короче 8 символов', { type: 'password', autoComplete: 'new-password' })}
        {mutation.isError && Object.keys(fieldErrors).length === 0 && (
          <p className="bad">{mutation.error instanceof ApiError ? mutation.error.message : 'Нет связи с сервером'}</p>
        )}
        <button
          type="submit"
          className="primary big"
          disabled={mutation.isPending || !form.full_name || !form.phone || !form.password}
        >
          {mutation.isPending ? 'Регистрируем…' : 'Зарегистрироваться'}
        </button>
        <p className="muted">
          <small>
            Уже есть аккаунт? <Link to="/login">Войти</Link>
          </small>
        </p>
      </form>
    </section>
  )
}
