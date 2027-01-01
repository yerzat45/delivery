import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { load } from '@2gis/mapgl'
import type { HtmlMarker, Map as MapGLMap } from '@2gis/mapgl/types'
import { fetchConfig, type LiveCourier } from '../api'

type MapGLAPI = Awaited<ReturnType<typeof load>>
type Point = [number, number]

const km = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 1, minimumFractionDigits: 1 })

/** «350 м», «4,2 км». */
export function formatDistance(m: number): string {
  if (m < 1000) return `${Math.max(10, Math.round(m / 10) * 10)} м`
  return `${km.format(m / 1000)} км`
}

/** «≈ 12 мин», «≈ 1 ч 5 мин». */
export function formatDuration(s: number): string {
  const min = Math.max(1, Math.round(s / 60))
  if (min < 60) return `≈ ${min} мин`
  return `≈ ${Math.floor(min / 60)} ч${min % 60 ? ` ${min % 60} мин` : ''}`
}

/** «только что», «3 мин назад». */
export function formatAgo(iso: string, now = Date.now()): string {
  const min = Math.floor((now - new Date(iso).getTime()) / 60_000)
  return min < 1 ? 'только что' : `${min} мин назад`
}

/** Сколько осталось курьеру: расстояние, время по дороге и когда пришла точка. */
export function LiveDistance({ live, toLabel = 'До вас' }: { live: LiveCourier; toLabel?: string }) {
  return (
    <p className="live-distance">
      <strong>
        {toLabel} {formatDistance(live.distance_m)}
      </strong>
      {live.by_road ? (
        live.duration_s != null && <> · {formatDuration(live.duration_s)}</>
      ) : (
        <small className="muted"> по прямой</small>
      )}
      <br />
      <small className="muted">Местоположение курьера обновлено {formatAgo(live.updated_at)}</small>
    </p>
  )
}

function pin(text: string, className: string, title: string) {
  const el = document.createElement('div')
  el.className = `map-pin ${className}`
  el.textContent = text
  el.title = title
  return el
}

/** Карта 2GIS: курьер и адрес вручения. Без ключа MapGL карты нет — остаётся только расстояние. */
export function LiveCourierMap({ live }: { live: LiveCourier }) {
  const config = useQuery({ queryKey: ['config'], queryFn: fetchConfig, staleTime: Infinity })
  const containerRef = useRef<HTMLDivElement>(null)
  const [api, setApi] = useState<{ mapgl: MapGLAPI; map: MapGLMap } | null>(null)
  const [failed, setFailed] = useState(false)
  const markersRef = useRef<HtmlMarker[]>([])
  const fittedRef = useRef(false)
  const key = config.data?.mapgl_key
  const courier: Point = [live.lon, live.lat]
  const target: Point = [live.delivery_lon, live.delivery_lat]

  useEffect(() => {
    if (!key || !containerRef.current) return
    let map: MapGLMap | null = null
    let cancelled = false
    load()
      .then((mapgl) => {
        if (cancelled || !containerRef.current) return
        map = new mapgl.Map(containerRef.current, { key, center: courier, zoom: 13 })
        setApi({ mapgl, map })
      })
      .catch(() => setFailed(true))
    return () => {
      cancelled = true
      markersRef.current.forEach((m) => m.destroy())
      markersRef.current = []
      map?.destroy()
      setApi(null)
      fittedRef.current = false
    }
    // Карта создаётся один раз на ключ; точки обновляет эффект ниже.
  }, [key])

  useEffect(() => {
    if (!api) return
    const { mapgl, map } = api
    markersRef.current.forEach((m) => m.destroy())
    markersRef.current = [
      new mapgl.HtmlMarker(map, { coordinates: target, html: pin('B', 'pin-b', 'Адрес вручения'), anchor: [14, 14] }),
      new mapgl.HtmlMarker(map, {
        coordinates: courier,
        html: pin('К', 'pin-courier', 'Курьер'),
        anchor: [14, 14],
        zIndex: 10,
      }),
    ]
    // Подгоняем карту один раз, дальше пользователь двигает её сам.
    if (!fittedRef.current) {
      fittedRef.current = true
      map.fitBounds(
        {
          southWest: [Math.min(courier[0], target[0]), Math.min(courier[1], target[1])],
          northEast: [Math.max(courier[0], target[0]), Math.max(courier[1], target[1])],
        },
        { padding: { top: 40, bottom: 40, left: 40, right: 40 }, maxZoom: 16 },
      )
    }
  }, [api, live.lat, live.lon, live.delivery_lat, live.delivery_lon])

  if (!key || failed) return null
  return <div className="live-map" ref={containerRef} aria-label="Карта: курьер и адрес вручения" />
}
