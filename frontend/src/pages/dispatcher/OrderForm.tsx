import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, createOrder, type NewOrder, type Order } from '../../api'
import { AddressField } from './AddressField'

const empty: NewOrder = {
  sender_name: '',
  sender_phone: '',
  pickup_address: '',
  recipient_name: '',
  recipient_phone: '',
  delivery_address: '',
  comment: '',
}

export function OrderForm() {
  const queryClient = useQueryClient()
  const [form, setForm] = useState<NewOrder>(empty)
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  // Ключ пересоздаёт поля адреса после сохранения, чтобы сбросить результат проверки.
  const [formKey, setFormKey] = useState(0)
  const [created, setCreated] = useState<Order | null>(null)

  const mutation = useMutation({
    mutationFn: createOrder,
    onSuccess: (order) => {
      setCreated(order)
      setForm(empty)
      setFieldErrors({})
      setFormKey((k) => k + 1)
      queryClient.invalidateQueries({ queryKey: ['orders'] })
    },
    onError: (e) => {
      setFieldErrors(e instanceof ApiError ? e.fields : {})
    },
  })

  function set<K extends keyof NewOrder>(key: K, value: NewOrder[K]) {
    setForm((f) => ({ ...f, [key]: value }))
    setFieldErrors(({ [key]: _, ...rest }) => rest)
    setCreated(null)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    mutation.mutate(form)
  }

  const text = (key: keyof NewOrder, label: string, props: Record<string, string> = {}) => (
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

  return (
    <form className="card order-form" onSubmit={submit} key={formKey}>
      <h2>Новая заявка</h2>
      <div className="form-grid">
        <fieldset>
          <legend>Отправитель</legend>
          {text('sender_name', 'Имя или организация')}
          {text('sender_phone', 'Телефон', { type: 'tel', placeholder: '+7 700 123 45 67' })}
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
          {text('recipient_phone', 'Телефон', { type: 'tel', placeholder: '+7 700 123 45 67' })}
          <AddressField
            name="delivery_address"
            label="Адрес доставки"
            value={form.delivery_address}
            error={fieldErrors.delivery_address}
            onChange={(v) => set('delivery_address', v)}
          />
        </fieldset>
      </div>
      <label className="field">
        <span>Комментарий</span>
        <textarea name="comment" rows={2} value={form.comment} onChange={(e) => set('comment', e.target.value)} />
        {fieldErrors.comment && <small className="bad">{fieldErrors.comment}</small>}
      </label>

      <div className="form-actions">
        <button type="submit" className="primary" disabled={mutation.isPending}>
          {mutation.isPending ? 'Сохраняем…' : 'Создать заявку'}
        </button>
        {mutation.isError && <span className="bad">{mutation.error.message}</span>}
        {created && (
          <span className="ok">
            Заявка №{created.id} создана, код отслеживания <code>{created.tracking_code}</code>
          </span>
        )}
      </div>
    </form>
  )
}
