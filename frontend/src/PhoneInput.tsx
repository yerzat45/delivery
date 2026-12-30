import { useLayoutEffect, useRef, type InputHTMLAttributes } from 'react'
import { formatPhone, looksLikePhone } from './phone'

type Props = Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange'> & {
  value: string
  onChange: (value: string) => void
  /**
   * Поле «логин или телефон»: маска включается, только когда ввод похож на номер,
   * и «+7» заранее не подставляется.
   */
  loginMode?: boolean
}

const countDigits = (s: string) => s.replace(/\D/g, '').length

/** Поле телефона с маской +7 747 669 8715; курсор остаётся у той же цифры. */
export function PhoneInput({ value, onChange, loginMode = false, onFocus, onBlur, ...rest }: Props) {
  const ref = useRef<HTMLInputElement>(null)
  const caret = useRef<number | null>(null)

  useLayoutEffect(() => {
    if (caret.current !== null && ref.current && document.activeElement === ref.current) {
      ref.current.setSelectionRange(caret.current, caret.current)
    }
    caret.current = null
  }, [value])

  function handleChange(raw: string, cursor: number | null) {
    if (loginMode && !looksLikePhone(raw)) {
      onChange(raw)
      return
    }
    const next = formatPhone(raw)
    if (cursor !== null) {
      // Сколько цифр стояло перед курсором; если код страны дописали мы, цифр стало на одну больше.
      const rawDigits = countDigits(raw)
      const shift = rawDigits <= 11 ? countDigits(next) - rawDigits : 0
      let want = countDigits(raw.slice(0, cursor)) + shift
      let pos = 0
      while (pos < next.length && want > 0) {
        if (/\d/.test(next[pos])) want--
        pos++
      }
      caret.current = cursor >= raw.length ? next.length : pos
    }
    onChange(next)
  }

  return (
    <input
      ref={ref}
      type="tel"
      inputMode="tel"
      autoComplete="tel"
      placeholder="+7 700 123 4567"
      {...rest}
      value={value}
      onChange={(e) => handleChange(e.target.value, e.target.selectionStart)}
      onFocus={(e) => {
        if (!loginMode && !value) onChange('+7 ')
        onFocus?.(e)
      }}
      onBlur={(e) => {
        if (!loginMode && formatPhone(value) === '+7') onChange('')
        onBlur?.(e)
      }}
    />
  )
}
