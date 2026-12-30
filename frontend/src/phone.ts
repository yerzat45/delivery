/**
 * Телефоны Казахстана: на экране +7 747 669 8715, на сервере хранится +77476698715
 * (сервер сам убирает пробелы, поэтому отправлять можно отформатированное значение).
 */

/** Цифры номера после кода страны 7 (не больше 10). */
function nationalDigits(raw: string): string {
  const digits = raw.replace(/\D/g, '')
  const plus = raw.trim().startsWith('+')
  // Вставили 10 цифр без кода страны (747 669 8715) — это и есть номер.
  if (!plus && digits.length === 10) return digits
  // «+7…», «7…» и «8…»: первая цифра — код страны (или 8 вместо него); иначе код дописываем сами.
  const national = plus || digits[0] === '7' || digits[0] === '8' ? digits.slice(1) : digits
  return national.slice(0, 10)
}

/** Приводит ввод к виду «+7 747 669 8715». Пустой ввод остаётся пустым, одиночный «+» — «+». */
export function formatPhone(raw: string): string {
  if (!/\d/.test(raw)) return raw.trim() === '+' ? '+' : ''
  const d = nationalDigits(raw)
  const groups = [d.slice(0, 3), d.slice(3, 6), d.slice(6, 10)].filter(Boolean)
  return ['+7', ...groups].join(' ')
}

/** Для поля «Логин или телефон»: форматируем, только если ввод похож на телефон. */
export function looksLikePhone(raw: string): boolean {
  return /^\s*[+\d]/.test(raw) && !/[^\d\s+()-]/.test(raw)
}

/** Номер для показа: +77476698715 → +7 747 669 8715 (другие форматы — как есть). */
export function displayPhone(phone: string): string {
  return /^\+7\d{10}$/.test(phone) ? formatPhone(phone) : phone
}
