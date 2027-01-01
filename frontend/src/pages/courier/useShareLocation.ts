import { useEffect, useState } from 'react'
import { sendCourierLocation } from '../../api'

export type ShareState = 'off' | 'waiting' | 'sharing' | 'denied' | 'unavailable' | 'error'

// Точку отправляем не чаще раза в 20 секунд; если телефон стоит на месте и браузер не шлёт новых
// точек, повторяем последнюю раз в 30 секунд, чтобы клиент видел, что курьер на связи.
const minInterval = 20_000
const repeatEvery = 30_000

/**
 * Передаёт геопозицию курьера на сервер, пока enabled (есть забранный заказ или заказ в пути).
 * Браузер спросит разрешение при первом включении.
 */
export function useShareLocation(enabled: boolean): ShareState {
  const [state, setState] = useState<ShareState>('off')

  useEffect(() => {
    if (!enabled) {
      setState('off')
      return
    }
    if (!window.isSecureContext || !('geolocation' in navigator)) {
      setState('unavailable')
      return
    }
    setState('waiting')
    let latest: GeolocationPosition | null = null
    let lastSent = 0
    let sending = false

    const send = (pos: GeolocationPosition) => {
      if (sending) return
      sending = true
      lastSent = Date.now()
      const { latitude, longitude, accuracy } = pos.coords
      sendCourierLocation({ lat: latitude, lon: longitude, accuracy: Number.isFinite(accuracy) ? accuracy : undefined })
        .then(() => setState('sharing'))
        .catch(() => {
          // Связь пропала — попробуем со следующей точкой.
          lastSent = 0
        })
        .finally(() => {
          sending = false
        })
    }

    const watch = navigator.geolocation.watchPosition(
      (pos) => {
        latest = pos
        if (Date.now() - lastSent >= minInterval) send(pos)
      },
      (err) => setState(err.code === err.PERMISSION_DENIED ? 'denied' : 'error'),
      { enableHighAccuracy: true, maximumAge: 10_000, timeout: 60_000 },
    )
    const timer = window.setInterval(() => {
      if (latest && Date.now() - lastSent >= repeatEvery - 1000) send(latest)
    }, repeatEvery)

    return () => {
      navigator.geolocation.clearWatch(watch)
      window.clearInterval(timer)
    }
  }, [enabled])

  return state
}

export const shareMessages: Record<Exclude<ShareState, 'off'>, string> = {
  waiting: 'Определяем геопозицию…',
  sharing: 'Геопозиция передаётся: клиент и получатель видят, где вы и сколько осталось.',
  denied:
    'Доступ к геопозиции запрещён. Разрешите его для этого сайта в настройках браузера — тогда клиент и получатель увидят, где вы и сколько осталось.',
  unavailable: 'Браузер не даёт геопозицию: откройте сайт по HTTPS или в другом браузере.',
  error: 'Не удалось определить геопозицию. Проверьте, что она включена на телефоне.',
}
