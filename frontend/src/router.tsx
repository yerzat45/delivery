import { createBrowserRouter } from 'react-router'
import { Layout } from './Layout'
import { RequireRole } from './RequireRole'
import { HomePage } from './pages/HomePage'
import { LoginPage } from './pages/LoginPage'
import { DispatcherPage } from './pages/DispatcherPage'
import { CourierPage } from './pages/CourierPage'
import { DispatcherLayout } from './pages/dispatcher/DispatcherLayout'
import { CouriersPage } from './pages/dispatcher/CouriersPage'
import { ClientsPage } from './pages/dispatcher/ClientsPage'
import { TrackPage } from './pages/TrackPage'
import { RegisterPage } from './pages/RegisterPage'
import { ClientPage } from './pages/ClientPage'

export const router = createBrowserRouter([
  {
    element: <Layout />,
    children: [
      { path: '/', element: <HomePage /> },
      { path: '/login', element: <LoginPage /> },
      { path: '/register', element: <RegisterPage /> },
      {
        path: '/client',
        element: (
          <RequireRole role="client">
            <ClientPage />
          </RequireRole>
        ),
      },
      {
        path: '/dispatcher',
        element: (
          <RequireRole role="dispatcher">
            <DispatcherLayout />
          </RequireRole>
        ),
        children: [
          { index: true, element: <DispatcherPage /> },
          { path: 'couriers', element: <CouriersPage /> },
          { path: 'clients', element: <ClientsPage /> },
        ],
      },
      {
        path: '/courier',
        element: (
          <RequireRole role="courier">
            <CourierPage />
          </RequireRole>
        ),
      },
      // Публично: получатель отслеживает доставку по коду.
      { path: '/track', element: <TrackPage /> },
      { path: '/track/:code', element: <TrackPage /> },
    ],
  },
])
