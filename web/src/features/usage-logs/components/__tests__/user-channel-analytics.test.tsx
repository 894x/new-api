import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { UserChannelAnalytics } from '../user-channel-analytics'

const navigation = vi.hoisted(() => ({
  navigate: vi.fn(),
  search: {
    username: 'alice',
    startTime: undefined as number | undefined,
    endTime: undefined as number | undefined,
  },
}))

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  getRouteApi: () => ({ useSearch: () => navigation.search }),
  useNavigate: () => navigation.navigate,
}))

beforeEach(() => {
  navigation.search = {
    username: 'alice',
    startTime: undefined,
    endTime: undefined,
  }
  navigation.navigate.mockClear()
  useAuthStore.setState({
    auth: {
      ...useAuthStore.getState().auth,
      user: { id: 1, username: 'admin', role: 100 },
    },
  })
  vi.spyOn(api, 'get').mockImplementation(async (url: string) => ({
    data: {
      success: true,
      data: url.includes('user_channel_stats')
        ? [
            {
              channel_id: 7,
              channel_name: 'Test channel',
              count: 1,
              prompt_tokens: 3,
              completion_tokens: 2,
              quota: 1,
              rpm: 1,
              tpm: 5,
              first_at: 1793059201,
              last_at: 1793059201,
            },
          ]
        : { items: [] },
    },
  }))
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  useAuthStore.setState(useAuthStore.getInitialState(), true)
})

function renderAnalytics() {
  const client = new QueryClient()
  return render(<UserChannelAnalytics />, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
}

test('a username-only link shows and queries the entire local day', async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 11, 18, 7, 41))
  renderAnalytics()
  expect(
    screen.getByRole('button', {
      name: '2026-12-18 00:00:00 ~ 2026-12-18 23:59:59',
    })
  ).toBeVisible()
  fireEvent.click(await screen.findByRole('button', { name: 'View details' }))
  const startTime = new Date(2026, 11, 18).getTime()
  const endTime = new Date(2026, 11, 19).getTime() - 1
  const request = vi
    .mocked(api.get)
    .mock.calls.find(([url]) => url.includes('user_channel_stats'))
  const params = new URLSearchParams(request?.[0].split('?')[1])
  expect(params.get('start_timestamp')).toBe(String(startTime / 1000))
  expect(params.get('end_timestamp')).toBe(String(Math.floor(endTime / 1000)))
  expect(navigation.navigate).toHaveBeenCalledWith(
    expect.objectContaining({
      search: { username: 'alice', channel: '7', startTime, endTime },
    })
  )
})

test.each(['unmount', 'pagehide', 'user change'])(
  'leaving via %s aborts the pending analytics request',
  async (event) => {
    const signals: AbortSignal[] = []
    vi.mocked(api.get).mockImplementation((url, config) => {
      if (!url.includes('user_channel_stats')) {
        return Promise.resolve({ data: { data: { items: [] } } })
      }
      signals.push(config?.signal as AbortSignal)
      return new Promise(() => {})
    })
    const view = renderAnalytics()
    await waitFor(() => expect(signals[0]?.aborted).toBe(false))
    if (event === 'pagehide') {
      fireEvent(window, new Event('pagehide'))
    } else if (event === 'user change') {
      navigation.search.username = 'bob'
      view.rerender(<UserChannelAnalytics />)
      await waitFor(() => expect(signals[1]?.aborted).toBe(false))
    } else {
      view.unmount()
    }
    expect(signals[0].aborted).toBe(true)
  }
)

test('cancelling a running search allows a new search with the same filters', async () => {
  vi.mocked(api.get)
    .mockResolvedValueOnce({ data: { data: { items: [] } } })
    .mockImplementationOnce(() => new Promise(() => {}))
  renderAnalytics()
  fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
  expect(await screen.findByText('Cancelled')).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'Search' }))
  expect(await screen.findByText('Test channel')).toBeVisible()
})

test('a timeout shows a retry action without automatically restarting the query', async () => {
  vi.mocked(api.get)
    .mockResolvedValueOnce({ data: { data: { items: [] } } })
    .mockResolvedValueOnce({
      data: { success: false, message: 'Request timed out' },
    })
  renderAnalytics()
  expect(await screen.findByText('Request timed out')).toBeVisible()
  expect(screen.queryByText('No data')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByText('Test channel')).toBeVisible()
})

test('opens channel details with the committed user and historical time window', async () => {
  navigation.search.startTime = 1793059200000
  navigation.search.endTime = 1793145600000
  renderAnalytics()
  fireEvent.click(await screen.findByRole('button', { name: 'View details' }))
  await waitFor(() =>
    expect(navigation.navigate).toHaveBeenCalledWith({
      to: '/usage-logs/$section',
      params: { section: 'common' },
      search: { ...navigation.search, channel: '7' },
    })
  )
})
