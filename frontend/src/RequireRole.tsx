import type { ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router'
import { homeFor, useSession, type Role } from './auth'

/** Пускает только вошедшего пользователя с нужной ролью; иначе — на вход или в свой раздел. */
export function RequireRole({ role, children }: { role: Role; children: ReactNode }) {
  const session = useSession()
  const location = useLocation()
  if (!session) {
    const next = encodeURIComponent(location.pathname + location.search)
    return <Navigate to={`/login?next=${next}`} replace />
  }
  if (session.user.role !== role) return <Navigate to={homeFor(session.user.role)} replace />
  return <>{children}</>
}
