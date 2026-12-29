import { useState } from 'react'
import { ApiError, geocode, type GeocodeResult } from '../../api'

type Check =
  | { state: 'idle' }
  | { state: 'loading' }
  | { state: 'found'; result: GeocodeResult; query: string }
  | { state: 'error'; message: string }

type Props = {
  name: string
  label: string
  value: string
  error?: string
  onChange: (value: string) => void
}

/** Поле адреса с проверкой через Геокодер 2GIS. */
export function AddressField({ name, label, value, error, onChange }: Props) {
  const [check, setCheck] = useState<Check>({ state: 'idle' })

  async function runCheck() {
    const q = value.trim()
    if (!q || (check.state === 'found' && check.query === q)) return
    setCheck({ state: 'loading' })
    try {
      const [result] = await geocode(q)
      setCheck({ state: 'found', result, query: q })
    } catch (e) {
      setCheck({ state: 'error', message: e instanceof ApiError ? e.message : 'Не удалось проверить адрес' })
    }
  }

  return (
    <label className="field">
      <span>{label}</span>
      <div className="address-row">
        <input
          name={name}
          value={value}
          onChange={(e) => {
            onChange(e.target.value)
            setCheck({ state: 'idle' })
          }}
          onBlur={(e) => {
            // Фокус ушёл на кнопку отправки: адрес проверит сервер при сохранении.
            // Иначе появившаяся подсказка сдвинет кнопку и клик по ней потеряется.
            const next = e.relatedTarget
            if (next instanceof HTMLButtonElement && next.type === 'submit') return
            runCheck()
          }}
          placeholder="Улица, дом"
          aria-invalid={Boolean(error)}
        />
        <button type="button" onClick={runCheck} disabled={!value.trim() || check.state === 'loading'}>
          Проверить в 2GIS
        </button>
      </div>
      {check.state === 'loading' && <small className="muted">Ищем адрес…</small>}
      {check.state === 'found' && (
        <small className="ok">
          Найден: {check.result.address} ({check.result.lat.toFixed(5)}, {check.result.lon.toFixed(5)})
        </small>
      )}
      {check.state === 'error' && <small className="bad">{check.message}</small>}
      {error && check.state !== 'error' && <small className="bad">{error}</small>}
    </label>
  )
}
