import { useSyncExternalStore } from 'react'

// Сессия: JWT и пользователь хранятся в localStorage, чтобы PWA курьера не просила входить
// при каждом открытии. Токен отправляется в заголовке Authorization (см. api.ts).

export type Role = 'dispatcher' | 'courier' | 'client'

export type User = {
  id: number
  login: string
  role: Role
  full_name: string
  courier_id: number | null
}

export type Session = { token: string; expiresAt: string; user: User }

const KEY = 'tms.session'
const listeners = new Set<() => void>()

function read(): Session | null {
  try {
    const s = JSON.parse(localStorage.getItem(KEY) ?? 'null') as Session | null
    if (!s?.token || new Date(s.expiresAt).getTime() <= Date.now()) return null
    return s
  } catch {
    return null
  }
}

let current = read()

function emit() {
  listeners.forEach((l) => l())
}

export function getSession(): Session | null {
  if (current && new Date(current.expiresAt).getTime() <= Date.now()) {
    setSession(null)
  }
  return current
}

export function setSession(s: Session | null) {
  current = s
  if (s) localStorage.setItem(KEY, JSON.stringify(s))
  else localStorage.removeItem(KEY)
  emit()
}

// Вход или выход в другой вкладке.
window.addEventListener('storage', (e) => {
  if (e.key === KEY) {
    current = read()
    emit()
  }
})

export function useSession(): Session | null {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => current,
  )
}

/** Куда вести пользователя после входа. */
export function homeFor(role: Role): string {
  if (role === 'courier') return '/courier'
  if (role === 'client') return '/client'
  return '/dispatcher'
}
