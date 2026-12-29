import { Navigate } from 'react-router'
import { homeFor, useSession } from '../auth'

/** Главная: вошедшего — в его раздел, остальных — на вход. */
export function HomePage() {
  const session = useSession()
  return <Navigate to={session ? homeFor(session.user.role) : '/login'} replace />
}
