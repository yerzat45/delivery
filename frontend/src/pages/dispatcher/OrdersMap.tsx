import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { load } from '@2gis/mapgl'
import type { HtmlMarker, Map as MapGLMap } from '@2gis/mapgl/types'
import { fetchConfig, fetchCourierLocations, statusLabels, type Order } from '../../api'
import { formatAgo } from '../LiveCourier'

type MapGLAPI = Awaited<ReturnType<typeof load>>

type Props = {
  orders: Order[]
  selected: Order | null
  onSelect: (id: number) => void
}

type Point = [number, number]

function deliveryPoint(o: Order): Point | null {
  return o.delivery_lon != null && o.delivery_lat != null ? [o.delivery_lon, o.delivery_lat] : null
}

function pickupPoint(o: Order): Point | null {
  return o.pickup_lon != null && o.pickup_lat != null ? [o.pickup_lon, o.pickup_lat] : null
}

function bounds(points: Point[]) {
  const lons = points.map((p) => p[0])
  const lats = points.map((p) => p[1])
  return {
    southWest: [Math.min(...lons), Math.min(...lats)],
    northEast: [Math.max(...lons), Math.max(...lats)],
  }
}

function pinElement(text: string, className: string, title: string, onClick?: () => void) {
  const el = document.createElement('div')
  el.className = `map-pin ${className}`
  el.textContent = text
  el.title = title
  if (onClick) {
    el.addEventListener('click', onClick)
    el.style.cursor = 'pointer'
  }
  return el
}

/** Карта 2GIS MapGL с точками доставки заявок и курьерами в пути. Выбранная заявка — точки A (забор) и B (доставка). */
export function OrdersMap({ orders, selected, onSelect }: Props) {
  const config = useQuery({ queryKey: ['config'], queryFn: fetchConfig, staleTime: Infinity })
  const containerRef = useRef<HTMLDivElement>(null)
  const [api, setApi] = useState<{ mapgl: MapGLAPI; map: MapGLMap } | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const markersRef = useRef<HtmlMarker[]>([])
  const courierMarkersRef = useRef<HtmlMarker[]>([])
  const locations = useQuery({ queryKey: ['couriers', 'locations'], queryFn: fetchCourierLocations, refetchInterval: 20_000 })
  const fittedRef = useRef(false)
  const onSelectRef = useRef(onSelect)
  onSelectRef.current = onSelect

  const key = config.data?.mapgl_key
  const center = config.data?.map_center

  // Создание карты.
  useEffect(() => {
    if (!key || !containerRef.current) return
    let map: MapGLMap | null = null
    let cancelled = false
    load()
      .then((mapgl) => {
        if (cancelled || !containerRef.current) return
        map = new mapgl.Map(containerRef.current, {
          key,
          center: center ?? [71.43, 51.13],
          zoom: center ? 11 : 4,
        })
        setApi({ mapgl, map })
      })
      .catch((e) => setLoadError(e instanceof Error ? e.message : String(e)))
    return () => {
      cancelled = true
      markersRef.current.forEach((m) => m.destroy())
      markersRef.current = []
      courierMarkersRef.current.forEach((m) => m.destroy())
      courierMarkersRef.current = []
      map?.destroy()
      setApi(null)
      fittedRef.current = false
    }
  }, [key, center])

  // Маркеры.
  useEffect(() => {
    if (!api) return
    const { mapgl, map } = api
    markersRef.current.forEach((m) => m.destroy())
    markersRef.current = []
    const add = (coordinates: Point, el: HTMLElement, zIndex = 0) => {
      markersRef.current.push(new mapgl.HtmlMarker(map, { coordinates, html: el, anchor: [14, 14], zIndex }))
    }

    const points: Point[] = []
    for (const o of orders) {
      if (o.id === selected?.id) continue
      const p = deliveryPoint(o)
      if (!p) continue
      points.push(p)
      add(
        p,
        pinElement(String(o.id), `status-${o.status}`, `№${o.id} · ${statusLabels[o.status]} · ${o.delivery_address}`, () =>
          onSelectRef.current(o.id),
        ),
      )
    }

    if (selected) {
      const a = pickupPoint(selected)
      const b = deliveryPoint(selected)
      if (a) add(a, pinElement('A', 'pin-a selected', `Забор: ${selected.pickup_address}`), 10)
      if (b) add(b, pinElement('B', 'pin-b selected', `Доставка: ${selected.delivery_address}`), 10)
      const sel = [a, b].filter((p): p is Point => p != null)
      if (sel.length === 2) {
        map.fitBounds(bounds(sel), { padding: { top: 60, bottom: 60, left: 60, right: 60 }, maxZoom: 16 })
      } else if (sel.length === 1) {
        map.setCenter(sel[0])
      }
      return
    }

    // Один раз подгоняем карту под все точки; дальше не мешаем диспетчеру двигать её.
    if (!fittedRef.current && points.length > 0) {
      fittedRef.current = true
      if (points.length === 1) map.setCenter(points[0])
      else map.fitBounds(bounds(points), { padding: { top: 40, bottom: 40, left: 40, right: 40 }, maxZoom: 15 })
    }
  }, [api, orders, selected])

  // Курьеры с заказом в пути — отдельно от заявок, чтобы обновление точек не сдвигало карту.
  useEffect(() => {
    if (!api) return
    const { mapgl, map } = api
    courierMarkersRef.current.forEach((m) => m.destroy())
    courierMarkersRef.current = (locations.data ?? []).map(
      (l) =>
        new mapgl.HtmlMarker(map, {
          coordinates: [l.lon, l.lat],
          html: pinElement('К', 'pin-courier', `${l.courier_name} · ${formatAgo(l.recorded_at)}`),
          anchor: [14, 14],
          zIndex: 20,
        }),
    )
  }, [api, locations.data])

  if (config.isPending) return <div className="map map-placeholder muted">Загрузка карты…</div>
  if (config.isError) return <div className="map map-placeholder bad">Не удалось загрузить настройки карты</div>
  if (!key) {
    return (
      <div className="map map-placeholder muted">
        Карта 2GIS не настроена: задайте <code>DGIS_MAPGL_KEY</code> для backend.
      </div>
    )
  }
  if (loadError) return <div className="map map-placeholder bad">Не удалось загрузить 2GIS MapGL: {loadError}</div>
  return <div className="map" ref={containerRef} />
}
