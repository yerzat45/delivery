import { NavLink, Outlet } from 'react-router'

export function Layout() {
  return (
    <>
      <header className="header">
        <strong>TMS</strong>
        <nav>
          <NavLink to="/" end>Главная</NavLink>
          <NavLink to="/dispatcher">Диспетчер</NavLink>
          <NavLink to="/courier">Курьер</NavLink>
        </nav>
      </header>
      <main className="main">
        <Outlet />
      </main>
    </>
  )
}
