import { useParams } from 'react-router'

export function TrackPage() {
  const { code } = useParams()
  return (
    <section>
      <h1>Отслеживание заявки {code}</h1>
      <p>Статус доставки появится на этапе 5.</p>
    </section>
  )
}
