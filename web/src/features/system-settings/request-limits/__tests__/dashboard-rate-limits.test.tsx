import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { DashboardRateLimitsSection } from '../dashboard-rate-limits-section'

vi.mock('@/lib/api', () => ({ api: { put: vi.fn() } }))

const rule = { enabled: true, limit: 30, window_seconds: 60 }
const settings = {
  login: { ...rule, limit: 20, window_seconds: 1200 },
  refresh: { ...rule, limit: 120 },
  api: { ...rule, limit: 360, window_seconds: 180 },
  search: { ...rule, limit: 10 },
  log_query: rule,
  critical_ip: rule,
  refresh_ip: rule,
  api_ip: rule,
}

function show(raw = JSON.stringify(settings)) {
  const client = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  })
  const actions = document.createElement('div')
  document.body.append(actions)
  render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={actions}>
        <DashboardRateLimitsSection raw={raw} />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
  return actions
}

afterEach(() => {
  cleanup()
  document.body.replaceChildren()
  vi.clearAllMocks()
})

it('saves different account and IP windows together without changing unrelated limits', async () => {
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
  const actions = within(show())
  const save = actions.getByRole('button', { name: 'Save rate limits' })
  expect(save).toBeDisabled()
  const refresh = within(
    screen.getByRole('group', { name: 'Session refresh rate limit' })
  )
  expect(refresh.getByRole('spinbutton', { name: 'Requests' })).toHaveValue(120)
  fireEvent.change(refresh.getByRole('spinbutton', { name: 'Requests' }), {
    target: { value: '185' },
  })
  const ip = within(
    screen.getByRole('group', { name: 'Session refreshes per IP' })
  )
  fireEvent.change(ip.getByRole('spinbutton', { name: 'Window (seconds)' }), {
    target: { value: '90' },
  })
  fireEvent.click(screen.getByRole('switch', { name: 'Search rate limit' }))
  expect(
    screen.getByRole('switch', { name: 'Login and sensitive operations' })
  ).toHaveAttribute('aria-disabled', 'true')
  await waitFor(() => expect(save).toBeEnabled())
  fireEvent.click(save)
  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  const [path, body] = vi.mocked(api.put).mock.calls[0]
  expect(path).toBe('/api/option/')
  expect(body).toMatchObject({ key: 'DashboardRateLimits' })
  expect(JSON.parse((body as { value: string }).value)).toEqual({
    ...settings,
    refresh: { ...settings.refresh, limit: 185 },
    refresh_ip: { ...rule, window_seconds: 90 },
    search: { ...settings.search, enabled: false },
  })
  await waitFor(() => expect(save).toBeDisabled())
})

it('rejects invalid counts and windows and resets to the last saved values', async () => {
  const actions = within(show())
  const login = within(screen.getByRole('group', { name: 'Login rate limit' }))
  const count = login.getByRole('spinbutton', { name: 'Requests' })
  const duration = login.getByRole('spinbutton', { name: 'Window (seconds)' })
  fireEvent.change(count, { target: { value: '0' } })
  fireEvent.change(duration, { target: { value: '1201' } })
  const save = actions.getByRole('button', { name: 'Save rate limits' })
  await waitFor(() => expect(save).toBeEnabled())
  fireEvent.click(save)
  await waitFor(() => expect(duration).toHaveAttribute('aria-invalid', 'true'))
  expect(count).toHaveAttribute('aria-invalid', 'true')
  expect(api.put).not.toHaveBeenCalled()
  fireEvent.click(actions.getByRole('button', { name: 'Reset' }))
  expect(duration).toHaveValue(1200)
  expect(count).toHaveValue(20)
})

it('does not offer to overwrite incomplete server settings', () => {
  const actions = within(show('{}'))
  expect(screen.getByText('Failed to load settings')).toBeInTheDocument()
  expect(actions.queryByRole('button')).not.toBeInTheDocument()
})
