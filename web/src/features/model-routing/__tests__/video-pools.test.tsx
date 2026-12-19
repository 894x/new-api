/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  within,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import type { VideoPoolData, VideoValues } from '../video-pool-api'
import { VideoPoolControl } from '../video-pool-control'

const scope = { model: 'seedance-test', routing_group: 'default' }
const clients: QueryClient[] = []
afterEach(() => {
  clients.splice(0).forEach((c) => c.clear())
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function data(): VideoPoolData {
  const channel = {
    channel_id: 42,
    priority: 20,
    weight: 11,
    enabled: true,
    retry_times_override: 0,
  }
  const settings: VideoValues = {
    mode: 'priority',
    max_concurrent: 0,
    window_minutes: 60,
    min_samples: 3,
    target_seconds_per_second: 0,
    failure_threshold: 0,
    cooldown_seconds: 120,
    allow_estimates: false,
    exclude_queue: false,
    channels: [channel],
  }
  return {
    resolutions: ['480p', '720p', '1080p', '4k', 'unspecified'],
    pools: [
      {
        ...settings,
        mode: 'smart',
        resolution: '1080p',
        revision: 'r1',
        target_seconds_per_second: 8,
      },
    ],
    default_pool: {
      ...settings,
      resolution: '1080p',
      revision: '',
      window_minutes: 240,
      failure_threshold: 3,
    },
    incompatible: [],
    candidates: [{ ...channel, channel_name: 'Provider', available: true }],
    preview: {
      scope,
      inherited: false,
      active: 2,
      full: false,
      window_minutes: 60,
      sample_limit: 5000,
      candidates: [
        {
          ...channel,
          rank: 1,
          active: 2,
          samples: 3,
          estimated_samples: 1,
          successes: 3,
          failures: 1,
          average_seconds: 32,
          queue_samples: 3,
          average_queue_seconds: 2,
          timed_successes: 3,
          seconds_per_second: 6.25,
          state: 'measured',
        },
      ],
    },
  }
}

function mount(
  opts: {
    user?: number
    readOnly?: boolean
    monitor?: boolean
    service?: number
  } = {}
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <VideoPoolControl
        scope={{ ...scope, user_id: opts.user, service_type_id: opts.service }}
        canWrite={!opts.readOnly}
        monitorOnly={opts.monitor}
        resolutions={['1080p']}
      />
    </QueryClientProvider>
  )
  fireEvent.click(
    screen.getByRole('button', {
      name: opts.monitor ? 'Video routing metrics' : 'Resolution pools',
    })
  )
}

test('a new tier starts with the server defaults and keeps its target when switching to smart routing', async () => {
  const fixture = data()
  fixture.pools = []
  fixture.preview.inherited = true
  fixture.default_pool.target_seconds_per_second = 30
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: fixture },
  })
  const user = userEvent.setup()
  mount()
  expect(
    await screen.findByRole('spinbutton', { name: 'Sample window (minutes)' })
  ).toHaveValue(240)
  expect(
    screen.getByRole('spinbutton', {
      name: 'Consecutive failures before cooldown',
    })
  ).toHaveValue(3)
  await user.click(
    screen.getByRole('combobox', { name: 'Scheduling strategy' })
  )
  await user.click(await screen.findByRole('option', { name: 'Smart routing' }))
  expect(
    await screen.findByRole('spinbutton', {
      name: 'Target seconds per output second',
    })
  ).toHaveValue(30)
  expect(
    screen.getByRole('spinbutton', { name: 'Minimum samples' })
  ).toHaveValue(3)
})

test('a personal draft preserves the service pool including explicit zero limits', async () => {
  const fixture = data()
  fixture.effective_pool = {
    ...fixture.pools[0],
    target_seconds_per_second: 0,
    window_minutes: 90,
    failure_threshold: 0,
  }
  fixture.pools = []
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: fixture },
  })
  mount({ user: 24 })
  expect(
    await screen.findByRole('spinbutton', { name: 'Sample window (minutes)' })
  ).toHaveValue(90)
  expect(
    screen.getByRole('spinbutton', {
      name: 'Consecutive failures before cooldown',
    })
  ).toHaveValue(0)
  expect(
    screen.getByRole('spinbutton', { name: 'Target seconds per output second' })
  ).toHaveValue(0)
})

test('service tier saves the measured speed target with this revision and preserves explicit zero retries', async () => {
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: data() } })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true, data: [] } })
  mount({ service: 7 })
  const target = await screen.findByRole('spinbutton', {
    name: 'Target seconds per output second',
  })
  expect(target).toHaveValue(8)
  expect(screen.queryByText('Probe traffic (%)')).not.toBeInTheDocument()
  expect(screen.getByText('Based on history')).toBeVisible()
  expect(screen.getByText('Valid historical samples')).toBeVisible()
  expect(get).toHaveBeenCalledWith('/api/channel/video-routing-pools', {
    params: { ...scope, service_type_id: 7, resolution: '1080p' },
  })
  const dialog = within(screen.getByRole('dialog'))
  expect(dialog.getByRole('button', { name: '1080P' })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  expect(
    within(
      dialog.getByRole('region', { name: 'Video routing metrics' })
    ).getByText('6.25')
  ).toBeVisible()
  fireEvent.click(
    dialog.getByRole('switch', {
      name: 'Exclude queue time',
    })
  )
  fireEvent.change(target, { target: { value: '4.5' } })
  expect(dialog.getByRole('button', { name: '720P' })).toBeDisabled()
  fireEvent.click(dialog.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith(
      '/api/channel/video-routing-pools',
      {
        pools: [
          {
            ...data().pools[0],
            target_seconds_per_second: 4.5,
            exclude_queue: true,
          },
        ],
      },
      { params: { ...scope, service_type_id: 7 } }
    )
  )
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
})

test('narrow screens show labelled speed and reliability, with queue time on the details tab', async () => {
  vi.stubGlobal('innerWidth', 390)
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: data() },
  })
  mount({ monitor: true, readOnly: true })
  const metrics = within(
    await screen.findByRole('region', { name: 'Video routing metrics' })
  )
  expect(
    metrics.getByText('Seconds per output second', { selector: 'dt' })
  ).toBeVisible()
  expect(metrics.getByText('6.25')).toBeVisible()
  expect(metrics.getByText('75%')).toBeVisible()
  const details = screen.getByRole('tab', { name: 'Details' })
  fireEvent.click(details)
  expect(details).toHaveAttribute('aria-selected', 'true')
  expect(
    await screen.findByText('Average queue time (s)', { selector: 'dt' })
  ).toBeVisible()
  expect(
    screen.getByText('Estimated samples', { selector: 'dt' })
  ).toBeVisible()
})

test('batch copy uses the original revision of each selected pool even after a preview refresh', async () => {
  const user = userEvent.setup()
  const original = data()
  original.pools.push({
    ...original.pools[0],
    resolution: '720p',
    revision: 'r2',
    mode: 'priority',
  })
  const updated = {
    ...original,
    pools: original.pools.map((p) => ({ ...p, revision: 'someone-else' })),
    preview: { ...original.preview, active: 9 },
  }
  vi.spyOn(api, 'get')
    .mockResolvedValueOnce({ data: { success: true, data: original } })
    .mockResolvedValue({ data: { success: true, data: updated } })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true, data: [] } })
  mount()
  const copies = await screen.findByRole('combobox', {
    name: 'Select resolutions',
  })
  await user.click(copies)
  await user.click(await screen.findByRole('option', { name: '720P' }))
  await user.keyboard('{Escape}')
  await user.click(await screen.findByRole('button', { name: 'Refresh' }))
  await screen.findByText('9 active tasks')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  const prompt = within(await screen.findByRole('alertdialog'))
  expect(put).not.toHaveBeenCalled()
  await user.click(prompt.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith(
      '/api/channel/video-routing-pools',
      {
        pools: [
          original.pools[0],
          { ...original.pools[0], resolution: '720p', revision: 'r2' },
        ],
      },
      { params: scope }
    )
  )
})

test('a personal tier can be restored only after confirmation, without sending the service type', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: data() },
  })
  const remove = vi
    .spyOn(api, 'delete')
    .mockResolvedValue({ data: { success: true, data: null } })
  mount({ user: 24 })
  fireEvent.click(
    await screen.findByRole('button', { name: 'Restore inheritance' })
  )
  expect(remove).not.toHaveBeenCalled()
  const confirm = within(await screen.findByRole('alertdialog'))
  fireEvent.click(confirm.getByRole('button', { name: 'Restore inheritance' }))
  await waitFor(() =>
    expect(remove).toHaveBeenCalledWith('/api/user/24/video-routing-pools', {
      params: scope,
      data: { resolution: '1080p', revision: 'r1' },
    })
  )
})

test('invalid cooldown blocks saving and closing an edited draft with Escape asks before discarding', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: data() },
  })
  const put = vi.spyOn(api, 'put')
  mount()
  fireEvent.change(
    await screen.findByRole('spinbutton', {
      name: 'Consecutive failures before cooldown',
    }),
    { target: { value: '2' } }
  )
  const field = screen.getByRole('spinbutton', { name: 'Cooldown (seconds)' })
  fireEvent.change(field, { target: { value: '3601' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(field).toHaveAttribute('aria-invalid', 'true'))
  expect(put).not.toHaveBeenCalled()
  await user.keyboard('{Escape}')
  const dialog = within(await screen.findByRole('alertdialog'))
  fireEvent.click(dialog.getByRole('button', { name: 'Cancel' }))
  expect(field).toHaveValue(3601)
})

test('an inherited empty tier is deny-all only after explicit confirmation', async () => {
  const fixture = data()
  fixture.pools = []
  fixture.default_pool.channels = []
  fixture.preview.candidates = []
  fixture.preview.inherited = true
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: fixture },
  })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true, data: [] } })
  mount()
  expect(
    await screen.findByText('No eligible channels for this resolution')
  ).toBeVisible()
  fireEvent.click(
    screen.getByRole('button', { name: 'Create resolution pool' })
  )
  const confirm = within(await screen.findByRole('alertdialog'))
  expect(put).not.toHaveBeenCalled()
  fireEvent.click(confirm.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith(
      '/api/channel/video-routing-pools',
      {
        pools: [
          expect.objectContaining({
            resolution: '1080p',
            channels: [],
            revision: '',
          }),
        ],
      },
      { params: scope }
    )
  )
})

test('read-only monitoring can retry a failed load and switch tiers without exposing mutations', async () => {
  const get = vi
    .spyOn(api, 'get')
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValue({ data: { success: true, data: data() } })
  mount({ readOnly: true, monitor: true })
  expect(
    await screen.findByText('Failed to load or save video routing pools')
  ).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: /retry/i }))
  expect(
    await screen.findByRole('region', { name: 'Video routing metrics' })
  ).toBeVisible()
  const dialog = within(screen.getByRole('dialog'))
  fireEvent.click(dialog.getByRole('button', { name: '720P' }))
  await waitFor(() =>
    expect(get).toHaveBeenLastCalledWith('/api/channel/video-routing-pools', {
      params: { ...scope, resolution: '720p' },
    })
  )
  expect(dialog.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
  expect(dialog.queryByRole('spinbutton')).not.toBeInTheDocument()
})
