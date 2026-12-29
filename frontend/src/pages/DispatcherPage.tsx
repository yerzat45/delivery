import { OrderForm } from './dispatcher/OrderForm'
import { OrdersTable } from './dispatcher/OrdersTable'

export function DispatcherPage() {
  return (
    <section>
      <h1>Диспетчерская</h1>
      <OrderForm />
      <OrdersTable />
    </section>
  )
}
