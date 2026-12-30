import { NavLink, Outlet, useNavigate } from 'react-router'
import { useQueryClient } from '@tanstack/react-query'
import { logout } from './api'
import { useSession } from './auth'

export function Layout() {
  const session = useSession()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const role = session?.user.role

  return (
    <>
      <header className="header">
        <strong>TMS</strong>
        <nav>
          {role === 'dispatcher' && <NavLink to="/dispatcher">Диспетчерская</NavLink>}
          {role === 'courier' && <NavLink to="/courier">Мои заявки</NavLink>}
          {role === 'client' && <NavLink to="/client">Мои заказы</NavLink>}
          <NavLink to="/track">Отследить</NavLink>
        </nav>
        <div className="header-user">
          {session ? (
            <>
              <span className="muted">{session.user.full_name || session.user.login}</span>
              <button
                type="button"
                className="link"
                onClick={() => {
                  logout()
                  queryClient.clear() // данные прошлого пользователя не должны остаться в кэше
                  navigate('/login')
                }}
              >
                Выйти
              </button>
            </>
          ) : (
            <NavLink to="/login">Войти</NavLink>
          )}
        </div>
      </header>
      <main className="main">
        <Outlet />
      </main>
    </>
  )
}
