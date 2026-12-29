import { createBrowserRouter } from 'react-router'
import { Layout } from './Layout'
import { RequireRole } from './RequireRole'
import { HomePage } from './pages/HomePage'
import { LoginPage } from './pages/LoginPage'
import { DispatcherPage } from './pages/DispatcherPage'
import { CourierPage } from './pages/CourierPage'
import { DispatcherLayout } from './pages/dispatcher/DispatcherLayout'
import { CouriersPage } from './pages/dispatcher/CouriersPage'
import { TrackPage } from './pages/TrackPage'

export const router = createBrowserRouter([
  {
    element: <Layout />,
    children: [
      { path: '/', element: <HomePage /> },
      { path: '/login', element: <LoginPage /> },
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
