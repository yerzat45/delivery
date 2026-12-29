import { createBrowserRouter } from 'react-router'
import { Layout } from './Layout'
import { HomePage } from './pages/HomePage'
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
      {
        path: '/dispatcher',
        element: <DispatcherLayout />,
        children: [
          { index: true, element: <DispatcherPage /> },
          { path: 'couriers', element: <CouriersPage /> },
        ],
      },
      { path: '/courier', element: <CourierPage /> },
      { path: '/track', element: <TrackPage /> },
      { path: '/track/:code', element: <TrackPage /> },
    ],
  },
])
