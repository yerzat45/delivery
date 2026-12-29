import { createBrowserRouter } from 'react-router'
import { Layout } from './Layout'
import { HomePage } from './pages/HomePage'
import { DispatcherPage } from './pages/DispatcherPage'
import { CourierPage } from './pages/CourierPage'
import { TrackPage } from './pages/TrackPage'

export const router = createBrowserRouter([
  {
    element: <Layout />,
    children: [
      { path: '/', element: <HomePage /> },
      { path: '/dispatcher', element: <DispatcherPage /> },
      { path: '/courier', element: <CourierPage /> },
      { path: '/track/:code', element: <TrackPage /> },
    ],
  },
])
