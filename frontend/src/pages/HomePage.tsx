import { useQuery } from '@tanstack/react-query'
import { fetchHealth } from '../api'

export function HomePage() {
  const health = useQuery({ queryKey: ['health'], queryFn: fetchHealth, retry: false })

  return (
    <section>
      <h1>Сервис адресной доставки</h1>
      <p>
        Состояние API:{' '}
        {health.isPending && 'проверяем…'}
        {health.isError && <span className="bad">недоступно ({health.error.message})</span>}
        {health.isSuccess && (
          <span className="ok">
            {health.data.status}, БД: {health.data.db}
          </span>
        )}
      </p>
    </section>
  )
}
