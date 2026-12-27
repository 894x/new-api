import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { test, expect, vi } from 'vitest'

import { api } from '@/lib/api'

import { EventHooksSection } from '..'

const hook = {
  id: 'a',
  name: 'Payments',
  enabled: true,
  topups: true,
  errors: false,
  version: 2,
  host: 'example.com',
  filters: {
    channels: [],
    models: [],
    status_codes: [],
    providers: ['stripe'],
  },
}
function renderHooks(populated = false, invalidFilters = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  const items = populated
    ? [
        {
          id: 1,
          endpoint_id: 'a',
          event_id: 'evt_1',
          status: 'failed',
          type: 'topup.succeeded',
          http_status: 403,
          attempts: 1,
          updated_at: 1730000000,
          duration_ms: 30,
        },
      ]
    : []
  const endpoints = populated
    ? [{ ...hook, invalid_filters: invalidFilters }]
    : []
  vi.spyOn(api, 'get').mockImplementation(async (path) => ({
    data: {
      success: true,
      data: path.endsWith('deliveries') ? { items, more: false } : endpoints,
    },
  }))
  render(
    <QueryClientProvider client={client}>
      <EventHooksSection />
    </QueryClientProvider>
  )
  return userEvent.setup()
}

test('requires an event and saves filters before revealing the signing key once', async () => {
  const user = renderHooks()
  const put = vi.spyOn(api, 'put').mockResolvedValue({
    data: { success: true, data: { secret: 'whsec_sample' } },
  })
  expect(await screen.findByText('No webhooks yet')).toBeVisible()
  expect(
    screen.getByText(
      'Request errors are sent from memory. Only top-up notifications are saved for redelivery.'
    )
  ).toBeVisible()
  expect(screen.getByText('Top-up delivery history')).toBeVisible()
  expect(
    screen.queryByRole('combobox', { name: 'Event' })
  ).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Add webhook' }))
  const form = within(await screen.findByRole('dialog'))
  await user.type(form.getByLabelText('Name'), 'Errors')
  await user.type(
    form.getByLabelText('Webhook URL'),
    'https://example.com/notify'
  )
  await user.click(form.getByRole('button', { name: 'Save' }))
  expect(await form.findByText('Select at least one event')).toBeVisible()
  expect(put).not.toHaveBeenCalled()
  await user.click(form.getByRole('switch', { name: 'Request error logged' }))
  await user.type(form.getByLabelText('HTTP status codes'), '429,503')
  await user.click(form.getByRole('button', { name: 'Save' }))
  expect(await screen.findByText('whsec_sample')).toBeVisible()
  expect(put).toHaveBeenCalledWith(
    '/api/event-hooks/',
    expect.objectContaining({
      errors: true,
      topups: false,
      filters: expect.objectContaining({ status_codes: [429, 503] }),
    })
  )
  await user.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByText('whsec_sample')).not.toBeInTheDocument()
  )
})

test('pausing keeps the masked address and subscriptions unchanged', async () => {
  const user = renderHooks(true)
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: {} } })
  await user.click(
    await screen.findByRole('switch', { name: 'Enabled Payments' })
  )
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/event-hooks/a',
      expect.objectContaining({
        enabled: false,
        url: '',
        filters: hook.filters,
        version: 2,
      })
    )
  )
})

test('replaying a failed delivery needs confirmation', async () => {
  const user = renderHooks(true)
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  await user.click(await screen.findByRole('button', { name: 'Retry' }))
  expect(post).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Continue' }))
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith('/api/event-hooks/deliveries/1/replay')
  )
})

test('a rejected update keeps the form open without revealing a key', async () => {
  const user = renderHooks(true)
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: false, message: 'failed' } })
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  const form = within(await screen.findByRole('dialog'))
  await user.click(form.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(post).toHaveBeenCalled())
  await waitFor(() =>
    expect(form.getByRole('button', { name: 'Save' })).toBeEnabled()
  )
  expect(screen.queryByText('Signing key')).not.toBeInTheDocument()
})

test('damaged filters disable the quick switch and explain how to repair them', async () => {
  const user = renderHooks(true, true)
  expect(await screen.findByText('Repair filters')).toBeVisible()
  expect(
    screen.getByRole('switch', { name: 'Enabled Payments' })
  ).toHaveAttribute('aria-disabled', 'true')
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  expect(
    within(await screen.findByRole('dialog')).getByRole('alert')
  ).toHaveTextContent('Saved filters could not be read')
})
