import { useState, type FormEvent } from 'react'
import { Link, Navigate, useLocation, useNavigate } from 'react-router'
import { useMutation } from '@tanstack/react-query'
import { ApiError, login } from '../api'
import { homeFor, useSession } from '../auth'
import { PhoneInput } from '../PhoneInput'

export function LoginPage() {
  const session = useSession()
  const navigate = useNavigate()
  const location = useLocation()
  const next = new URLSearchParams(location.search).get('next')
  const [form, setForm] = useState({ login: '', password: '' })

  const mutation = useMutation({
    mutationFn: () => login(form.login, form.password),
    onSuccess: (user) => {
      // Возвращаем туда, куда шли, если это раздел этой роли.
      const home = homeFor(user.role)
      navigate(next && next.startsWith(home) ? next : home, { replace: true })
    },
  })

  if (session && !mutation.isPending && !mutation.isSuccess) {
    return <Navigate to={homeFor(session.user.role)} replace />
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    mutation.mutate()
  }

  return (
    <section className="login">
      <form className="card" onSubmit={submit}>
        <h1>Вход</h1>
        <label className="field">
          <span>Логин или телефон</span>
          <PhoneInput
            loginMode
            name="login"
            type="text"
            inputMode="text"
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            placeholder="ivan или +7 700 123 4567"
            value={form.login}
            onChange={(login) => setForm({ ...form, login })}
            autoFocus
          />
        </label>
        <label className="field">
          <span>Пароль</span>
          <input
            name="password"
            type="password"
            autoComplete="current-password"
            value={form.password}
            onChange={(e) => setForm({ ...form, password: e.target.value })}
          />
        </label>
        {mutation.isError && (
          <p className="bad">
            {mutation.error instanceof ApiError ? mutation.error.message : 'Нет связи с сервером'}
          </p>
        )}
        <button type="submit" className="primary big" disabled={mutation.isPending || !form.login || !form.password}>
          {mutation.isPending ? 'Входим…' : 'Войти'}
        </button>
        <p className="muted">
          <small>
            Хотите оформить доставку? <Link to="/register">Зарегистрируйтесь</Link>. Курьеру логин и пароль выдаёт диспетчер.
          </small>
        </p>
      </form>
    </section>
  )
}
