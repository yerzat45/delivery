import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, createOrder, updateOrder, type Order, type OrderFields } from '../../api'
import { displayPhone } from '../../phone'
import { PhoneInput } from '../../PhoneInput'
import { AddressField } from './AddressField'

const empty: OrderFields = {
  sender_name: '',
  sender_phone: '',
  pickup_address: '',
  recipient_name: '',
  recipient_phone: '',
  delivery_address: '',
  comment: '',
}

function fieldsOf(o: Order): OrderFields {
  return {
    sender_name: o.sender_name,
    sender_phone: o.sender_phone,
    pickup_address: o.pickup_address,
    recipient_name: o.recipient_name,
    recipient_phone: o.recipient_phone,
    delivery_address: o.delivery_address,
    comment: o.comment,
  }
}

type Props = {
  /** Заявка для редактирования; без неё форма создаёт новую. */
  order?: Order
  onSaved: (order: Order) => void
  onCancel?: () => void
  /** Как создать заказ (по умолчанию — от имени диспетчера). */
  create?: (f: OrderFields) => Promise<Order>
  /** Начальные значения новой заявки (например, отправитель — сам клиент). */
  initial?: Partial<OrderFields>
  title?: string
  submitLabel?: string
}

export function OrderForm({ order, onSaved, onCancel, create = createOrder, initial, title, submitLabel }: Props) {
  const queryClient = useQueryClient()
  const [form, setForm] = useState<OrderFields>(() => {
    const f = order ? fieldsOf(order) : { ...empty, ...initial }
    return { ...f, sender_phone: displayPhone(f.sender_phone), recipient_phone: displayPhone(f.recipient_phone) }
  })
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const mutation = useMutation({
    mutationFn: (f: OrderFields) => (order ? updateOrder(order.id, f) : create(f)),
    onSuccess: (saved) => {
      setFieldErrors({})
      queryClient.invalidateQueries({ queryKey: ['orders'] })
      queryClient.invalidateQueries({ queryKey: ['history', saved.id] })
      onSaved(saved)
    },
    onError: (e) => {
      setFieldErrors(e instanceof ApiError ? e.fields : {})
    },
  })

  function set<K extends keyof OrderFields>(key: K, value: OrderFields[K]) {
    setForm((f) => ({ ...f, [key]: value }))
    setFieldErrors(({ [key]: _, ...rest }) => rest)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    mutation.mutate(form)
  }

  const text = (key: keyof OrderFields, label: string, props: Record<string, string> = {}) => (
    <label className="field">
      <span>{label}</span>
      <input
        name={key}
        value={form[key]}
        onChange={(e) => set(key, e.target.value)}
        aria-invalid={Boolean(fieldErrors[key])}
        {...props}
      />
      {fieldErrors[key] && <small className="bad">{fieldErrors[key]}</small>}
    </label>
  )

  const phone = (key: 'sender_phone' | 'recipient_phone') => (
    <label className="field">
      <span>Телефон</span>
      <PhoneInput
        name={key}
        value={form[key]}
        onChange={(v) => set(key, v)}
        aria-invalid={Boolean(fieldErrors[key])}
      />
      {fieldErrors[key] && <small className="bad">{fieldErrors[key]}</small>}
    </label>
  )

  return (
    <form className="card order-form" onSubmit={submit}>
      <h2>{order ? `Заявка №${order.id}: редактирование` : (title ?? 'Новая заявка')}</h2>
      <fieldset>
        <legend>Отправитель</legend>
        {text('sender_name', 'Имя или организация')}
        {phone('sender_phone')}
        <AddressField
          name="pickup_address"
          label="Адрес забора"
          value={form.pickup_address}
          error={fieldErrors.pickup_address}
          onChange={(v) => set('pickup_address', v)}
        />
      </fieldset>
      <fieldset>
        <legend>Получатель</legend>
        {text('recipient_name', 'Имя')}
        {phone('recipient_phone')}
        <AddressField
          name="delivery_address"
          label="Адрес доставки"
          value={form.delivery_address}
          error={fieldErrors.delivery_address}
          onChange={(v) => set('delivery_address', v)}
        />
      </fieldset>
      <label className="field">
        <span>Комментарий</span>
        <textarea name="comment" rows={2} value={form.comment} onChange={(e) => set('comment', e.target.value)} />
        {fieldErrors.comment && <small className="bad">{fieldErrors.comment}</small>}
      </label>

      <div className="form-actions">
        <button type="submit" className="primary" disabled={mutation.isPending}>
          {mutation.isPending ? 'Сохраняем…' : order ? 'Сохранить' : (submitLabel ?? 'Создать заявку')}
        </button>
        {onCancel && (
          <button type="button" onClick={onCancel}>
            Отмена
          </button>
        )}
        {mutation.isError && <span className="bad">{mutation.error.message}</span>}
      </div>
    </form>
  )
}
