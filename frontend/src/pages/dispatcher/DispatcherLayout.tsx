import { NavLink, Outlet } from 'react-router'

export function DispatcherLayout() {
  return (
    <div className="wide">
      <div className="subnav">
        <h1>Диспетчерская</h1>
        <nav>
          <NavLink to="/dispatcher" end>
            Заявки
          </NavLink>
          <NavLink to="/dispatcher/couriers">Курьеры</NavLink>
          <NavLink to="/dispatcher/clients">Клиенты</NavLink>
        </nav>
      </div>
      <Outlet />
    </div>
  )
}
